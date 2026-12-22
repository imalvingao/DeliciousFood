package trade

import (
	"context"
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
)

// 领域状态常量（与 0003_trade_sessions 迁移 CHECK 约束一致）。
const (
	SessionStatusDraft     = "draft"
	SessionStatusPublished = "published"
	SessionStatusCancelled = "cancelled"
	SessionStatusEnded     = "ended"

	DishStatusActive   = "active"
	DishStatusInactive = "inactive"

	MenuItemStatusActive   = "active"
	MenuItemStatusInactive = "inactive"

	SlotStatusActive = "active"
	SlotStatusFull   = "full"
	SlotStatusClosed = "closed"

	BookingStatusPendingPayment = "pending_payment"
	BookingStatusPaid           = "paid"
	BookingStatusConfirmed      = "confirmed"
	BookingStatusCancelled      = "cancelled"
	BookingStatusExpired        = "expired"
	BookingStatusRedeemed       = "redeemed"
	BookingStatusRefundPending  = "refund_pending"
	BookingStatusRefunded       = "refunded"
	BookingStatusClosedNoShow   = "closed_no_show"

	// 退款状态：DB 使用 success，API 层通过 RefundDTO 映射为 succeeded。
	PaymentStatusPaid              = "paid"
	PaymentStatusPartiallyRefunded = "partially_refunded"
	RefundStatusPending            = "pending"
	RefundStatusSuccess            = "success"
	RefundStatusFailed             = "failed"
	RefundStatusCancelled          = "cancelled"

	// ScopeMerchant 是 DB/审计层的商户范围名。
	ScopeMerchant = "merchant"

	// RolePlatformAdmin 是平台管理员角色名。
	RolePlatformAdmin = "platform_admin"

	// 商户有效状态。
	merchantStatusActive = "active"

	// 默认营业日切换点（小时）与时区回退。
	defaultBusinessDayCutoffHours = 6
	fallbackTimezone              = "Asia/Shanghai"
)

// 实体名（用于审计 target_type 与事件聚合类型）。
const (
	EntityDish            = "dish"
	EntitySession         = "business_session"
	EntitySessionMenuItem = "session_menu_item"
	EntityTimeSlot        = "time_slot"
	EntityBooking         = "booking"
	EntityRefund          = "refund"
)

// RuleSnapshot 是场次规则快照（已确认口径：订金比例、取消截止、退款/爽约文案、规则版本）。
type RuleSnapshot struct {
	DepositRatioBp    int    `json:"deposit_ratio_bp"`
	CancelCutoffHours int    `json:"cancel_cutoff_hours"`
	RefundPolicyText  string `json:"refund_policy_text"`
	MissedPolicyText  string `json:"missed_policy_text"`
	RuleVersion       string `json:"rule_version"`
}

// defaultRuleSnapshot 返回首期默认规则快照（订金 20%、不设取消截止线）。
func defaultRuleSnapshot() RuleSnapshot {
	return RuleSnapshot{
		DepositRatioBp:    2000,
		CancelCutoffHours: 0,
		RefundPolicyText:  "开席前顾客通过小程序通知商户取消并通知到商户的，全额退还订金；商户取消或变更地点的，全额退还订金。",
		MissedPolicyText:  "开席后未到店（爽约）的，订金不予退还。",
		RuleVersion:       "v1",
	}
}

// parseRuleSnapshot 解析规则快照 JSON；空或非法返回 false。
func parseRuleSnapshot(raw []byte) (RuleSnapshot, bool) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return RuleSnapshot{}, false
	}
	var rs RuleSnapshot
	if err := json.Unmarshal(raw, &rs); err != nil {
		return RuleSnapshot{}, false
	}
	if rs.RuleVersion == "" {
		return RuleSnapshot{}, false
	}
	return rs, true
}

// ruleSnapshotPtr 将规则快照 JSON 转为 OpenAPI 类型；空或非法返回 nil。
func ruleSnapshotPtr(raw []byte) *httpapi.RuleSnapshot {
	rs, ok := parseRuleSnapshot(raw)
	if !ok {
		return nil
	}
	v := RuleSnapshotDTO(rs)
	return &v
}

// ruleSnapshotJSON 序列化规则快照；序列化失败时使用默认快照。
func ruleSnapshotJSON(rs RuleSnapshot) []byte {
	b, err := json.Marshal(rs)
	if err != nil {
		b, _ = json.Marshal(defaultRuleSnapshot())
	}
	return b
}

// CanTransitionSession 判断场次状态迁移是否合法。
// 允许：draft→published/cancelled；published→cancelled/ended。
func CanTransitionSession(from, to string) bool {
	switch from {
	case SessionStatusDraft:
		return to == SessionStatusPublished || to == SessionStatusCancelled
	case SessionStatusPublished:
		return to == SessionStatusCancelled || to == SessionStatusEnded
	default:
		return false
	}
}

// CanTransitionBooking 判断订单状态迁移是否合法（T09 仅使用其中取消/退款相关路径）。
func CanTransitionBooking(from, to string) bool {
	switch from {
	case BookingStatusPendingPayment:
		return to == BookingStatusPaid || to == BookingStatusCancelled || to == BookingStatusExpired
	case BookingStatusPaid:
		return to == BookingStatusConfirmed || to == BookingStatusCancelled || to == BookingStatusRefundPending || to == BookingStatusRedeemed
	case BookingStatusConfirmed:
		return to == BookingStatusRedeemed || to == BookingStatusCancelled || to == BookingStatusRefundPending || to == BookingStatusClosedNoShow
	case BookingStatusRefundPending:
		return to == BookingStatusRefunded
	default:
		return false
	}
}

// computeBusinessDay 按城市时区与营业日切换点计算业务日（返回 UTC 零点的日期）。
// 本地时间减去 cutoff 小时后取日期；时区非法时回退 Asia/Shanghai，仍失败则回退 UTC。
func computeBusinessDay(now time.Time, tz string, cutoffHours int) time.Time {
	loc, err := time.LoadLocation(strings.TrimSpace(tz))
	if err != nil || strings.TrimSpace(tz) == "" || strings.TrimSpace(tz) == "Local" {
		loc, err = time.LoadLocation(fallbackTimezone)
		if err != nil {
			loc = time.UTC
		}
	}
	local := now.In(loc).Add(-time.Duration(cutoffHours) * time.Hour)
	y, m, d := local.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// Actor 是执行写操作的主体信息（来自认证会话）。
type Actor struct {
	ID        string
	Role      string
	RequestID string
	IP        string
}

func (a Actor) event(scopeType, scopeID, action, targetType, targetID string, before, after any) audit.Event {
	return audit.Event{
		ActorID:    a.ID,
		ActorType:  audit.ActorTypeUser,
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

func (a Actor) merchantScope(merchantID string) (string, string) {
	return ScopeMerchant, merchantID
}

// Page 是服务层分页参数（已校验）。
type Page struct {
	Page     int
	PageSize int
}

// Offset 返回 SQL OFFSET。
func (p Page) Offset() int { return (p.Page - 1) * p.PageSize }

// Limit 返回 SQL LIMIT。
func (p Page) Limit() int { return p.PageSize }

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

// txRetry 标记事务内遇到的瞬时并发错误，由 withWriteTx 以全新事务重试。
type txRetry struct {
	raw    error
	mapped *apperr.E
}

func (r *txRetry) Error() string { return r.raw.Error() }

// writeTxMaxAttempts 是写事务遇到瞬时并发错误时的最大尝试次数（含首次）。
const writeTxMaxAttempts = 5

func (s *service) withWriteTx(ctx context.Context, fn func(tx *gorm.DB) error) error {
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

func mapWriteErr(err error, conflictMsg, fkViolationMsg string, retryDuplicate bool) error {
	if err == nil {
		return nil
	}
	mapped := dberr.Map(err, conflictMsg, fkViolationMsg)
	if dberr.IsRetryable(err) || (retryDuplicate && dberr.IsDuplicate(err)) {
		return &txRetry{raw: err, mapped: mapped}
	}
	return mapped
}

func runeLen(s string) int { return utf8.RuneCountInString(s) }

// ---- 输入类型 ----

// DishInput 是菜品创建/更新输入。
type DishInput struct {
	Name        string
	Description *string
	ImageURL    *string
	PriceFen    int
	Status      *string
}

// SessionItemInput 是场次菜单项输入。
type SessionItemInput struct {
	DishID   string
	PriceFen int
	TotalQty int
}

// SessionSlotInput 是场次时段输入。
type SessionSlotInput struct {
	StartAt  time.Time
	EndAt    time.Time
	Capacity int
}

// SessionInput 是场次创建/更新输入。HasItems/HasSlots 区分「未提供」与「显式清空」。
type SessionInput struct {
	Day      time.Time
	Title    *string
	Address  *string
	Note     *string
	StartAt  time.Time
	EndAt    time.Time
	Lat      *float64
	Lng      *float64
	Items    []SessionItemInput
	Slots    []SessionSlotInput
	HasItems bool
	HasSlots bool
}

// CopySessionInput 是复制上一场次的覆盖参数（零值表示沿用原场次并按日顺延）。
type CopySessionInput struct {
	Day     *time.Time
	StartAt *time.Time
	EndAt   *time.Time
}

// LocationInput 是场次地点变更输入。
type LocationInput struct {
	Address string
	Lat     *float64
	Lng     *float64
	Reason  *string
}

// MenuItemPatch 是场次菜单项局部更新输入。
type MenuItemPatch struct {
	IsSoldOut *bool
	PriceFen  *int
	Status    *string
	TotalQty  *int
}

// TimeSlotPatch 是单个时段的局部更新输入。
type TimeSlotPatch struct {
	ID       string
	Capacity *int
	Status   *string
}

// RefundInput 是退款触发输入。
type RefundInput struct {
	AmountFen      *int
	Reason         *string
	IdempotencyKey string
}

// SessionListFilter 是场次列表过滤条件。
type SessionListFilter struct {
	Status *string
	From   *time.Time
	To     *time.Time
}

// RefundAccess 是调用退款接口的商户侧访问信息（非商户/顾客调用时由调用方传 nil）。
type RefundAccess struct {
	MerchantID string
	IsOwner    bool
}

// ---- 视图类型（handler 转换为 OpenAPI DTO） ----

// BusinessSessionView 是场次 + 菜单项 + 时段视图。
type BusinessSessionView struct {
	Session BusinessSession
	Items   []SessionMenuItem
	Slots   []TimeSlot
}

// BusinessSessionDetailView 是场次详情视图（含订单汇总）。
type BusinessSessionDetailView struct {
	Session BusinessSession
	Items   []SessionMenuItem
	Slots   []TimeSlot
	Summary OrderSummary
}

// PrepSummaryView 是备菜汇总视图。
type PrepSummaryView struct {
	SessionID   string
	Items       []SessionMenuItem
	ItemSold    map[string]int
	Slots       []TimeSlot
	SlotSummary map[string]SlotBookingRow
	GeneratedAt time.Time
}

// MerchantTodayView 是商户今日主页视图。
type MerchantTodayView struct {
	Merchant MerchantRow
	Session  *BusinessSession
	Items    []SessionMenuItem
	Slots    []TimeSlot
	Next     *BusinessSession
	Rule     RuleSnapshot
}

// BookingView 是订单视图（含明细）。
type BookingView struct {
	Booking BookingRow
	Items   []BookingItemRow
}

// RefundBookingView 是退款触发结果视图。
type RefundBookingView struct {
	Booking BookingRow
	Items   []BookingItemRow
	Refund  RefundRow
}

// Service 是 trade 模块对外暴露的业务接口。
type Service interface {
	// 菜品库
	ListDishes(ctx context.Context, actor Actor, merchantID string, page Page) ([]Dish, int64, error)
	CreateDish(ctx context.Context, actor Actor, merchantID string, in DishInput) (*Dish, error)
	UpdateDish(ctx context.Context, actor Actor, merchantID, id string, in DishInput) (*Dish, error)

	// 场次
	ListSessions(ctx context.Context, actor Actor, merchantID string, f SessionListFilter, page Page) ([]BusinessSession, int64, error)
	GetSessionDetail(ctx context.Context, actor Actor, merchantID, id string) (*BusinessSessionDetailView, error)
	CreateSession(ctx context.Context, actor Actor, merchantID string, in SessionInput) (*BusinessSessionView, error)
	CopySession(ctx context.Context, actor Actor, merchantID string, in CopySessionInput) (*BusinessSessionView, error)
	UpdateSession(ctx context.Context, actor Actor, merchantID, id string, in SessionInput) (*BusinessSessionView, error)
	PublishSession(ctx context.Context, actor Actor, merchantID, id string) (*BusinessSessionView, error)
	CancelSession(ctx context.Context, actor Actor, merchantID, id, reason string) (*BusinessSessionView, error)
	ChangeSessionLocation(ctx context.Context, actor Actor, merchantID, id string, in LocationInput) (*BusinessSessionView, error)

	// 菜单项与时段
	UpdateSessionMenuItem(ctx context.Context, actor Actor, merchantID, id string, patch MenuItemPatch) (*SessionMenuItem, error)
	ListTimeSlots(ctx context.Context, actor Actor, merchantID string, sessionID *string) ([]TimeSlot, error)
	UpdateTimeSlots(ctx context.Context, actor Actor, merchantID string, patches []TimeSlotPatch) ([]TimeSlot, error)
	GetPrepSummary(ctx context.Context, actor Actor, merchantID, id string) (*PrepSummaryView, error)

	// 库存与时段容量（T10 下单/取消/释放资源时调用）
	AdjustSessionMenuItemSoldQty(ctx context.Context, sessionMenuItemID string, delta int) (*SessionMenuItem, error)
	ReserveTimeSlot(ctx context.Context, slotID string, delta int) (*TimeSlot, error)
	// ReleaseBookingInventory 幂等释放订单占用的库存与时段（供取消/过期/退款流程调用）。
	ReleaseBookingInventory(ctx context.Context, bookingID string) error

	// 公开查询
	GetMerchantToday(ctx context.Context, merchantID string) (*MerchantTodayView, error)
	ListPublicSessions(ctx context.Context, merchantID string, from, to *time.Time, page Page) ([]BusinessSession, int64, error)
	GetPublicSession(ctx context.Context, merchantID, sessionID string) (*BusinessSessionView, error)

	// 订单变更确认与退款触发
	AcknowledgeBookingChange(ctx context.Context, actor Actor, bookingID string) (*BookingView, error)
	RequestBookingRefund(ctx context.Context, actor Actor, bookingID string, in RefundInput, isAdmin bool, access *RefundAccess) (*RefundBookingView, error)
}

// service 是 Service 的实现。
type service struct {
	repo *Repo
	gdb  *gorm.DB
	clk  clock.Clock
}

// NewService 构造 trade 服务。clk 为空时使用系统时钟。
func NewService(repo *Repo, gdb *gorm.DB, clk clock.Clock) Service {
	if clk == nil {
		clk = clock.System{}
	}
	return &service{repo: repo, gdb: gdb, clk: clk}
}

func (s *service) now() time.Time { return s.clk.Now().UTC() }

// ---- 通用校验 ----

func trimStrPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := strings.TrimSpace(*p)
	if v == "" {
		return nil
	}
	return &v
}

func validLatLng(lat, lng *float64) *apperr.E {
	if lat != nil && (*lat < -90 || *lat > 90) {
		return validationErr("纬度超出范围", map[string]string{"lat": "范围 -90 到 90"})
	}
	if lng != nil && (*lng < -180 || *lng > 180) {
		return validationErr("经度超出范围", map[string]string{"lng": "范围 -180 到 180"})
	}
	return nil
}

// ---- 菜品库 ----

// ListDishes 分页查询商户菜品库。
func (s *service) ListDishes(ctx context.Context, actor Actor, merchantID string, page Page) ([]Dish, int64, error) {
	rows, total, err := s.repo.ListDishes(ctx, merchantID, page.Offset(), page.Limit())
	if err != nil {
		return nil, 0, dberr.Map(err, "", "")
	}
	return rows, total, nil
}

func validateDishInput(in DishInput) (DishInput, *apperr.E) {
	fields := map[string]string{}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		fields["name"] = "必填"
	} else if runeLen(in.Name) > 128 {
		fields["name"] = "长度不能超过 128 个字符"
	}
	if in.PriceFen < 0 {
		fields["price_fen"] = "不能小于 0"
	}
	if in.Description != nil && runeLen(strings.TrimSpace(*in.Description)) > 2000 {
		fields["description"] = "长度不能超过 2000 个字符"
	}
	if in.ImageURL != nil && runeLen(strings.TrimSpace(*in.ImageURL)) > 512 {
		fields["image_url"] = "长度不能超过 512 个字符"
	}
	if in.Status != nil {
		st := strings.TrimSpace(*in.Status)
		if st != DishStatusActive && st != DishStatusInactive {
			fields["status"] = "仅支持 active / inactive"
		} else {
			in.Status = &st
		}
	}
	if len(fields) > 0 {
		return in, validationErr("菜品参数校验失败", fields)
	}
	in.Description = trimStrPtr(in.Description)
	in.ImageURL = trimStrPtr(in.ImageURL)
	return in, nil
}

// CreateDish 创建菜品（默认 active）。
func (s *service) CreateDish(ctx context.Context, actor Actor, merchantID string, in DishInput) (*Dish, error) {
	in, appErr := validateDishInput(in)
	if appErr != nil {
		return nil, appErr
	}
	now := s.now()
	status := DishStatusActive
	if in.Status != nil {
		status = *in.Status
	}
	d := &Dish{
		ID:          idgen.NewAt(now, nil),
		MerchantID:  merchantID,
		Name:        in.Name,
		Description: in.Description,
		ImageURL:    in.ImageURL,
		PriceFen:    in.PriceFen,
		Status:      status,
		CreatedBy:   &actor.ID,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	err := s.withWriteTx(ctx, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		if err := s.repo.CreateDish(ctx, d); err != nil {
			return mapWriteErr(err, "菜品已存在", "", false)
		}
		scopeType, scopeID := actor.merchantScope(merchantID)
		return audit.Record(ctx, tx, actor.event(scopeType, scopeID, "dish.create", EntityDish, d.ID, nil, dishSnapshot(d)))
	})
	if err != nil {
		return nil, err
	}
	return d, nil
}

// UpdateDish 更新菜品（菜品须属于当前商户）。
func (s *service) UpdateDish(ctx context.Context, actor Actor, merchantID, id string, in DishInput) (*Dish, error) {
	in, appErr := validateDishInput(in)
	if appErr != nil {
		return nil, appErr
	}
	var updated *Dish
	err := s.withWriteTx(ctx, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		cur, err := s.repo.GetDishByID(ctx, id)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if cur == nil || cur.MerchantID != merchantID {
			return apperr.NotFound("菜品不存在")
		}
		before := dishSnapshot(cur)
		next := *cur
		next.Name = in.Name
		next.Description = in.Description
		next.ImageURL = in.ImageURL
		next.PriceFen = in.PriceFen
		if in.Status != nil {
			next.Status = *in.Status
		}
		next.UpdatedAt = s.now()
		if err := s.repo.UpdateDish(ctx, &next); err != nil {
			return mapWriteErr(err, "菜品已存在", "", false)
		}
		scopeType, scopeID := actor.merchantScope(merchantID)
		if err := audit.Record(ctx, tx, actor.event(scopeType, scopeID, "dish.update", EntityDish, next.ID, before, dishSnapshot(&next))); err != nil {
			return err
		}
		updated = &next
		return nil
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

func dishSnapshot(d *Dish) map[string]any {
	return map[string]any{
		"id":          d.ID,
		"merchant_id": d.MerchantID,
		"name":        d.Name,
		"price_fen":   d.PriceFen,
		"status":      d.Status,
	}
}

// ---- 场次 ----

func validateSessionBasic(in SessionInput) (SessionInput, *apperr.E) {
	fields := map[string]string{}
	if in.Day.IsZero() {
		fields["day"] = "必填"
	}
	if in.StartAt.IsZero() {
		fields["start_at"] = "必填"
	}
	if in.EndAt.IsZero() {
		fields["end_at"] = "必填"
	}
	if !in.StartAt.IsZero() && !in.EndAt.IsZero() && !in.StartAt.Before(in.EndAt) {
		fields["end_at"] = "结束时间必须晚于开始时间"
	}
	in.Title = trimStrPtr(in.Title)
	in.Address = trimStrPtr(in.Address)
	in.Note = trimStrPtr(in.Note)
	if in.Title != nil && runeLen(*in.Title) > 128 {
		fields["title"] = "长度不能超过 128 个字符"
	}
	if in.Address != nil && runeLen(*in.Address) > 255 {
		fields["address"] = "长度不能超过 255 个字符"
	}
	if in.Note != nil && runeLen(*in.Note) > 512 {
		fields["note"] = "长度不能超过 512 个字符"
	}
	if in.Lat != nil && (*in.Lat < -90 || *in.Lat > 90) {
		fields["lat"] = "范围 -90 到 90"
	}
	if in.Lng != nil && (*in.Lng < -180 || *in.Lng > 180) {
		fields["lng"] = "范围 -180 到 180"
	}
	seenDish := map[string]bool{}
	for i, it := range in.Items {
		prefix := "items[" + itoa(i) + "]"
		if strings.TrimSpace(it.DishID) == "" {
			fields[prefix+".dish_id"] = "必填"
		} else if seenDish[it.DishID] {
			fields[prefix+".dish_id"] = "菜品重复"
		}
		seenDish[it.DishID] = true
		if it.PriceFen < 0 {
			fields[prefix+".price_fen"] = "不能小于 0"
		}
		if it.TotalQty < 0 {
			fields[prefix+".total_qty"] = "不能小于 0"
		}
	}
	seenSlot := map[string]bool{}
	for i, sl := range in.Slots {
		prefix := "slots[" + itoa(i) + "]"
		if sl.StartAt.IsZero() {
			fields[prefix+".start_at"] = "必填"
		}
		if sl.EndAt.IsZero() {
			fields[prefix+".end_at"] = "必填"
		}
		if !sl.StartAt.IsZero() && !sl.EndAt.IsZero() && !sl.StartAt.Before(sl.EndAt) {
			fields[prefix+".end_at"] = "结束时间必须晚于开始时间"
		}
		if sl.Capacity < 0 {
			fields[prefix+".capacity"] = "不能小于 0"
		}
		key := sl.StartAt.UTC().Format(time.RFC3339Nano)
		if !sl.StartAt.IsZero() {
			if seenSlot[key] {
				fields[prefix+".start_at"] = "开始时间重复"
			}
			seenSlot[key] = true
		}
	}
	if len(fields) > 0 {
		return in, validationErr("场次参数校验失败", fields)
	}
	return in, nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func (s *service) requireActiveMerchant(ctx context.Context, merchantID string) (*MerchantRow, error) {
	m, err := s.repo.GetMerchantRow(ctx, merchantID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	if m == nil || m.Status != merchantStatusActive {
		return nil, apperr.NotFound("商户不存在")
	}
	return m, nil
}

// ListSessions 分页查询本商户场次。
func (s *service) ListSessions(ctx context.Context, actor Actor, merchantID string, f SessionListFilter, page Page) ([]BusinessSession, int64, error) {
	if f.Status != nil {
		st := strings.TrimSpace(*f.Status)
		switch st {
		case SessionStatusDraft, SessionStatusPublished, SessionStatusCancelled, SessionStatusEnded:
			f.Status = &st
		default:
			return nil, 0, validationErr("场次状态非法", map[string]string{"status": "仅支持 draft / published / cancelled / ended"})
		}
	}
	rows, total, err := s.repo.ListSessions(ctx, SessionFilter{
		MerchantID: merchantID,
		Status:     f.Status,
		From:       f.From,
		To:         f.To,
	}, page.Offset(), page.Limit())
	if err != nil {
		return nil, 0, dberr.Map(err, "", "")
	}
	return rows, total, nil
}

func (s *service) loadSessionView(ctx context.Context, sessionID string) (*BusinessSessionView, error) {
	items, err := s.repo.ListSessionMenuItems(ctx, []string{sessionID})
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	slots, err := s.repo.ListTimeSlotsBySession(ctx, sessionID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	if items == nil {
		items = []SessionMenuItem{}
	}
	if slots == nil {
		slots = []TimeSlot{}
	}
	return &BusinessSessionView{Items: items, Slots: slots}, nil
}

// GetSessionDetail 查询场次详情（含菜单项、时段与订单汇总）。
func (s *service) GetSessionDetail(ctx context.Context, actor Actor, merchantID, id string) (*BusinessSessionDetailView, error) {
	sess, err := s.repo.GetSessionByID(ctx, id)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	if sess == nil || sess.MerchantID != merchantID {
		return nil, apperr.NotFound("场次不存在")
	}
	view, err := s.loadSessionView(ctx, id)
	if err != nil {
		return nil, err
	}
	summary, err := s.repo.SessionOrdersSummary(ctx, id)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	return &BusinessSessionDetailView{Session: *sess, Items: view.Items, Slots: view.Slots, Summary: summary}, nil
}

// sessionItemInsert 根据输入与菜品库快照构造菜单项。
func (s *service) buildSessionItems(ctx context.Context, merchantID, sessionID string, inputs []SessionItemInput, now time.Time) ([]SessionMenuItem, error) {
	out := make([]SessionMenuItem, 0, len(inputs))
	for i, in := range inputs {
		dish, err := s.repo.GetDishByID(ctx, in.DishID)
		if err != nil {
			return nil, dberr.Map(err, "", "")
		}
		if dish == nil || dish.MerchantID != merchantID {
			return nil, validationErr("场次菜品不存在或不属于当前商户", map[string]string{"items[" + itoa(i) + "].dish_id": "菜品不存在"})
		}
		out = append(out, SessionMenuItem{
			ID:                  idgen.NewAt(now, nil),
			SessionID:           sessionID,
			MerchantID:          merchantID,
			DishID:              dish.ID,
			NameSnapshot:        dish.Name,
			DescriptionSnapshot: dish.Description,
			PriceFen:            in.PriceFen,
			Capacity:            in.TotalQty,
			SoldQty:             0,
			IsSoldOut:           false,
			Status:              MenuItemStatusActive,
			SortOrder:           i,
			CreatedAt:           now,
			UpdatedAt:           now,
		})
	}
	return out, nil
}

func buildSessionSlots(sessionID, merchantID string, inputs []SessionSlotInput, now time.Time) []TimeSlot {
	out := make([]TimeSlot, 0, len(inputs))
	for _, in := range inputs {
		out = append(out, TimeSlot{
			ID:          idgen.NewAt(now, nil),
			SessionID:   sessionID,
			MerchantID:  merchantID,
			StartTime:   in.StartAt.UTC(),
			EndTime:     in.EndAt.UTC(),
			Capacity:    in.Capacity,
			ReservedQty: 0,
			Status:      SlotStatusActive,
			CreatedAt:   now,
			UpdatedAt:   now,
		})
	}
	return out
}

// CreateSession 创建草稿场次（初始状态 draft，写入默认规则快照）。
func (s *service) CreateSession(ctx context.Context, actor Actor, merchantID string, in SessionInput) (*BusinessSessionView, error) {
	in, appErr := validateSessionBasic(in)
	if appErr != nil {
		return nil, appErr
	}
	merchant, err := s.requireActiveMerchant(ctx, merchantID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	sess := &BusinessSession{
		ID:               idgen.NewAt(now, nil),
		MerchantID:       merchantID,
		CityID:           merchant.CityID,
		Day:              in.Day.UTC(),
		Title:            in.Title,
		StartAt:          in.StartAt.UTC(),
		EndAt:            in.EndAt.UTC(),
		Address:          in.Address,
		Lat:              in.Lat,
		Lng:              in.Lng,
		Status:           SessionStatusDraft,
		Note:             in.Note,
		RuleSnapshotJSON: ruleSnapshotJSON(defaultRuleSnapshot()),
		Version:          0,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	var items []SessionMenuItem
	var slots []TimeSlot
	err = s.withWriteTx(ctx, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		items, err = s.buildSessionItems(ctx, merchantID, sess.ID, in.Items, now)
		if err != nil {
			return err
		}
		slots = buildSessionSlots(sess.ID, merchantID, in.Slots, now)
		if err := s.repo.CreateSession(ctx, sess); err != nil {
			return mapWriteErr(err, "场次已存在", "场次关联的商户或城市不存在", false)
		}
		for i := range items {
			if err := s.repo.CreateSessionMenuItem(ctx, &items[i]); err != nil {
				return mapWriteErr(err, "场次菜品重复", "场次或菜品不存在", false)
			}
		}
		for i := range slots {
			if err := s.repo.CreateTimeSlot(ctx, &slots[i]); err != nil {
				return mapWriteErr(err, "时段开始时间重复", "场次不存在", false)
			}
		}
		scopeType, scopeID := actor.merchantScope(merchantID)
		if err := audit.Record(ctx, tx, actor.event(scopeType, scopeID, "session.create", EntitySession, sess.ID, nil, sessionSnapshot(sess))); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &BusinessSessionView{Session: *sess, Items: items, Slots: slots}, nil
}

func sessionSnapshot(s *BusinessSession) map[string]any {
	return map[string]any{
		"id":          s.ID,
		"merchant_id": s.MerchantID,
		"day":         s.Day.Format("2006-01-02"),
		"start_at":    s.StartAt,
		"end_at":      s.EndAt,
		"address":     s.Address,
		"status":      s.Status,
		"version":     s.Version,
	}
}

// CopySession 复制上一已发布场次为新草稿（库存与时段占用清零）。
func (s *service) CopySession(ctx context.Context, actor Actor, merchantID string, in CopySessionInput) (*BusinessSessionView, error) {
	if in.Day != nil && in.Day.IsZero() {
		return nil, validationErr("day 非法", map[string]string{"day": "不能为空日期"})
	}
	merchant, err := s.requireActiveMerchant(ctx, merchantID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	var created *BusinessSessionView
	err = s.withWriteTx(ctx, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		src, err := s.repo.LatestPublishedSession(ctx, merchantID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if src == nil {
			return apperr.NotFound("该商户暂无已发布场次")
		}
		srcItems, err := s.repo.ListSessionMenuItems(ctx, []string{src.ID})
		if err != nil {
			return dberr.Map(err, "", "")
		}
		srcSlots, err := s.repo.ListTimeSlotsBySession(ctx, src.ID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		day := src.Day.UTC().AddDate(0, 0, 1)
		if in.Day != nil {
			day = in.Day.UTC()
		}
		// 默认整体顺延 1 天；显式指定 day 时按自然日差平移，指定 start_at 时按起止差平移，
		// 并同步平移时段，保证新场次日期、会话时间与时段保持一致。
		slotDelta := 24 * time.Hour
		startAt := src.StartAt.Add(slotDelta)
		if in.Day != nil && in.StartAt == nil {
			days := int(day.Sub(src.Day.UTC()).Hours() / 24)
			slotDelta = time.Duration(days) * 24 * time.Hour
			startAt = src.StartAt.Add(slotDelta)
		}
		if in.StartAt != nil {
			startAt = in.StartAt.UTC()
			slotDelta = startAt.Sub(src.StartAt.UTC())
		}
		endAt := src.EndAt.Add(slotDelta)
		if in.EndAt != nil {
			endAt = in.EndAt.UTC()
		} else if in.StartAt != nil || in.Day != nil {
			endAt = startAt.Add(src.EndAt.Sub(src.StartAt))
		}
		startAt = startAt.UTC()
		endAt = endAt.UTC()
		if !startAt.Before(endAt) {
			return validationErr("结束时间必须晚于开始时间", map[string]string{"end_at": "结束时间必须晚于开始时间"})
		}
		rule := defaultRuleSnapshot()
		if rs, ok := parseRuleSnapshot(src.RuleSnapshotJSON); ok {
			rule = rs
		}
		next := &BusinessSession{
			ID:               idgen.NewAt(now, nil),
			MerchantID:       merchantID,
			CityID:           merchant.CityID,
			Day:              day,
			Title:            src.Title,
			StartAt:          startAt,
			EndAt:            endAt,
			Address:          src.Address,
			Lat:              src.Lat,
			Lng:              src.Lng,
			Status:           SessionStatusDraft,
			Note:             src.Note,
			RuleSnapshotJSON: ruleSnapshotJSON(rule),
			Version:          0,
			CreatedAt:        now,
			UpdatedAt:        now,
		}
		items := make([]SessionMenuItem, 0, len(srcItems))
		for i, it := range srcItems {
			items = append(items, SessionMenuItem{
				ID:                  idgen.NewAt(now, nil),
				SessionID:           next.ID,
				MerchantID:          merchantID,
				DishID:              it.DishID,
				NameSnapshot:        it.NameSnapshot,
				DescriptionSnapshot: it.DescriptionSnapshot,
				PriceFen:            it.PriceFen,
				Capacity:            it.Capacity,
				SoldQty:             0,
				IsSoldOut:           false,
				Status:              MenuItemStatusActive,
				SortOrder:           i,
				CreatedAt:           now,
				UpdatedAt:           now,
			})
		}
		slots := make([]TimeSlot, 0, len(srcSlots))
		for _, sl := range srcSlots {
			slots = append(slots, TimeSlot{
				ID:          idgen.NewAt(now, nil),
				SessionID:   next.ID,
				MerchantID:  merchantID,
				StartTime:   sl.StartTime.Add(slotDelta),
				EndTime:     sl.EndTime.Add(slotDelta),
				Capacity:    sl.Capacity,
				ReservedQty: 0,
				Status:      SlotStatusActive,
				CreatedAt:   now,
				UpdatedAt:   now,
			})
		}
		if err := s.repo.CreateSession(ctx, next); err != nil {
			return mapWriteErr(err, "场次已存在", "场次关联的商户或城市不存在", false)
		}
		for i := range items {
			if err := s.repo.CreateSessionMenuItem(ctx, &items[i]); err != nil {
				return mapWriteErr(err, "场次菜品重复", "场次或菜品不存在", false)
			}
		}
		for i := range slots {
			if err := s.repo.CreateTimeSlot(ctx, &slots[i]); err != nil {
				return mapWriteErr(err, "时段开始时间重复", "场次不存在", false)
			}
		}
		scopeType, scopeID := actor.merchantScope(merchantID)
		if err := audit.Record(ctx, tx, actor.event(scopeType, scopeID, "session.copy", EntitySession, next.ID, map[string]any{"source_session_id": src.ID}, sessionSnapshot(next))); err != nil {
			return err
		}
		created = &BusinessSessionView{Session: *next, Items: items, Slots: slots}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return created, nil
}

// UpdateSession 编辑草稿场次（仅 draft 允许修改；替换 items/slots 时保留已售/已预订计数）。
func (s *service) UpdateSession(ctx context.Context, actor Actor, merchantID, id string, in SessionInput) (*BusinessSessionView, error) {
	// 先按资源存在性返回 404，再校验字段（保证不存在资源的非法请求也返回 404）。
	existing, err := s.repo.GetSessionByID(ctx, id)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	if existing == nil || existing.MerchantID != merchantID {
		return nil, apperr.NotFound("场次不存在")
	}
	in, appErr := validateSessionBasic(in)
	if appErr != nil {
		return nil, appErr
	}
	now := s.now()
	var result *BusinessSessionView
	err = s.withWriteTx(ctx, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		sess, err := s.repo.LockSession(ctx, id)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if sess == nil || sess.MerchantID != merchantID {
			return apperr.NotFound("场次不存在")
		}
		if sess.Status != SessionStatusDraft {
			return apperr.InvalidStateTransition(sess.Status, SessionStatusDraft, "")
		}
		before := sessionSnapshot(sess)
		existingItems, err := s.repo.LockSessionMenuItemsBySession(ctx, id)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		existingSlots, err := s.repo.LockTimeSlotsBySession(ctx, id)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		oldItemByDish := map[string]SessionMenuItem{}
		for _, it := range existingItems {
			oldItemByDish[it.DishID] = it
		}
		oldSlotByStart := map[string]TimeSlot{}
		for _, sl := range existingSlots {
			oldSlotByStart[sl.StartTime.UTC().Format(time.RFC3339Nano)] = sl
		}
		if in.HasItems {
			wantedDish := map[string]bool{}
			for i, itIn := range in.Items {
				wantedDish[itIn.DishID] = true
				if old, ok := oldItemByDish[itIn.DishID]; ok && old.SoldQty > 0 && itIn.TotalQty < old.SoldQty {
					return validationErr("场次菜品容量不能小于已售数量", map[string]string{"items[" + itoa(i) + "].total_qty": "不能小于已售数量"})
				}
			}
			for _, old := range existingItems {
				if old.SoldQty > 0 && !wantedDish[old.DishID] {
					return validationErr("已售出的场次菜品不能移除", map[string]string{"items": "已售出的菜品不能移除"})
				}
			}
		}
		if in.HasSlots {
			wantedSlot := map[string]bool{}
			for i, slIn := range in.Slots {
				key := slIn.StartAt.UTC().Format(time.RFC3339Nano)
				wantedSlot[key] = true
				if old, ok := oldSlotByStart[key]; ok && old.ReservedQty > 0 && slIn.Capacity < old.ReservedQty {
					return validationErr("时段容量不能小于已预订数量", map[string]string{"slots[" + itoa(i) + "].capacity": "不能小于已预订数量"})
				}
			}
			for _, old := range existingSlots {
				key := old.StartTime.UTC().Format(time.RFC3339Nano)
				if old.ReservedQty > 0 && !wantedSlot[key] {
					return validationErr("已预订的时段不能移除", map[string]string{"slots": "已预订的时段不能移除"})
				}
			}
		}

		sess.Day = in.Day.UTC()
		sess.Title = in.Title
		sess.Address = in.Address
		sess.Note = in.Note
		sess.StartAt = in.StartAt.UTC()
		sess.EndAt = in.EndAt.UTC()
		sess.Lat = in.Lat
		sess.Lng = in.Lng
		sess.UpdatedAt = now
		if err := s.repo.UpdateSession(ctx, sess); err != nil {
			return mapWriteErr(err, "场次已存在", "", false)
		}
		if in.HasItems {
			newItems, err := s.buildSessionItems(ctx, merchantID, id, in.Items, now)
			if err != nil {
				return err
			}
			kept := map[string]bool{}
			for i := range newItems {
				if old, ok := oldItemByDish[newItems[i].DishID]; ok {
					newItems[i].ID = old.ID
					newItems[i].SoldQty = old.SoldQty
					newItems[i].IsSoldOut = old.IsSoldOut || old.SoldQty >= newItems[i].Capacity
					newItems[i].Status = old.Status
					newItems[i].CreatedAt = old.CreatedAt
					kept[old.ID] = true
				}
				if err := s.repo.UpdateSessionMenuItem(ctx, &newItems[i]); err != nil {
					return mapWriteErr(err, "场次菜品重复", "场次或菜品不存在", false)
				}
			}
			for _, old := range existingItems {
				if kept[old.ID] {
					continue
				}
				if old.SoldQty > 0 {
					return validationErr("已售出的场次菜品不能移除", map[string]string{"items": "已售出的菜品不能移除"})
				}
				if err := s.repo.DeleteSessionMenuItem(ctx, old.ID); err != nil {
					return dberr.Map(err, "", "")
				}
			}
			// 已存在且被删除的项来自 UpdateSessionMenuItem 的 Create/Save 语义：
			// 新项 ID 为新生成，UpdateSessionMenuItem(Save) 会插入不存在的行。
		}
		if in.HasSlots {
			newSlots := buildSessionSlots(id, merchantID, in.Slots, now)
			kept := map[string]bool{}
			for i := range newSlots {
				key := newSlots[i].StartTime.UTC().Format(time.RFC3339Nano)
				if old, ok := oldSlotByStart[key]; ok {
					newSlots[i].ID = old.ID
					newSlots[i].ReservedQty = old.ReservedQty
					newSlots[i].Status = old.Status
					newSlots[i].CreatedAt = old.CreatedAt
					if newSlots[i].Status == SlotStatusFull && newSlots[i].Capacity > newSlots[i].ReservedQty {
						newSlots[i].Status = SlotStatusActive
					}
					kept[old.ID] = true
				}
				if err := s.repo.UpdateTimeSlot(ctx, &newSlots[i]); err != nil {
					return mapWriteErr(err, "时段开始时间重复", "场次不存在", false)
				}
			}
			for _, old := range existingSlots {
				if kept[old.ID] {
					continue
				}
				if old.ReservedQty > 0 {
					return validationErr("已预订的时段不能移除", map[string]string{"slots": "已预订的时段不能移除"})
				}
				if err := s.deleteTimeSlot(ctx, old.ID); err != nil {
					return err
				}
			}
		}
		scopeType, scopeID := actor.merchantScope(merchantID)
		if err := audit.Record(ctx, tx, actor.event(scopeType, scopeID, "session.update", EntitySession, sess.ID, before, sessionSnapshot(sess))); err != nil {
			return err
		}
		view, err := s.loadSessionView(ctx, id)
		if err != nil {
			return err
		}
		result = &BusinessSessionView{Session: *sess, Items: view.Items, Slots: view.Slots}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// deleteTimeSlot 删除时段（time_slot 无 Repo 删除方法时使用原始 SQL）。
func (s *service) deleteTimeSlot(ctx context.Context, id string) error {
	if err := s.repo.conn(ctx).Exec("DELETE FROM time_slot WHERE id = ?", id).Error; err != nil {
		return dberr.Map(err, "", "")
	}
	return nil
}

// onSale 判断菜单项是否可售（上架、未售罄且剩余库存 > 0）。
func onSale(it SessionMenuItem) bool {
	return it.Status == MenuItemStatusActive && !it.IsSoldOut && it.Capacity-it.SoldQty > 0
}

// PublishSession 发布草稿场次；校验 day、start<end、至少 1 个 on_sale 菜品、时段 capacity>0。
func (s *service) PublishSession(ctx context.Context, actor Actor, merchantID, id string) (*BusinessSessionView, error) {
	var result *BusinessSessionView
	err := s.withWriteTx(ctx, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		sess, err := s.repo.LockSession(ctx, id)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if sess == nil || sess.MerchantID != merchantID {
			return apperr.NotFound("场次不存在")
		}
		if sess.Status != SessionStatusDraft {
			return apperr.InvalidStateTransition(sess.Status, SessionStatusPublished, "")
		}
		items, err := s.repo.LockSessionMenuItemsBySession(ctx, id)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		slots, err := s.repo.LockTimeSlotsBySession(ctx, id)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		fields := map[string]string{}
		if sess.Day.IsZero() {
			fields["day"] = "必填"
		}
		if sess.StartAt.IsZero() || sess.EndAt.IsZero() || !sess.StartAt.Before(sess.EndAt) {
			fields["end_at"] = "结束时间必须晚于开始时间"
		}
		saleCount := 0
		for _, it := range items {
			if onSale(it) {
				saleCount++
			}
		}
		if saleCount < 1 {
			fields["items"] = "至少需要 1 个可售（on_sale）菜品"
		}
		totalCap := 0
		for _, sl := range slots {
			if sl.Capacity > 0 {
				totalCap += sl.Capacity
			}
		}
		if totalCap <= 0 {
			fields["slots"] = "至少需要 1 个容量大于 0 的时段"
		}
		if len(fields) > 0 {
			return validationErr("场次发布校验失败", fields)
		}
		now := s.now()
		before := sessionSnapshot(sess)
		sess.Status = SessionStatusPublished
		sess.PublishedAt = &now
		sess.Version++
		sess.UpdatedAt = now
		if err := s.repo.UpdateSession(ctx, sess); err != nil {
			return mapWriteErr(err, "场次已存在", "", false)
		}
		scopeType, scopeID := actor.merchantScope(merchantID)
		if err := audit.Record(ctx, tx, actor.event(scopeType, scopeID, "session.publish", EntitySession, sess.ID, before, sessionSnapshot(sess))); err != nil {
			return err
		}
		platformID, cityID := s.merchantPlatformCity(ctx, merchantID, sess.CityID)
		props, _ := json.Marshal(map[string]any{"session_id": sess.ID, "merchant_id": merchantID, "version": sess.Version})
		if err := s.repo.AppendEventLog(ctx, idgen.NewAt(now, nil), platformID, cityID, merchantID, actor.ID,
			"session_published", string(props), "session_published:"+sess.ID+":"+itoa(sess.Version), now); err != nil {
			return dberr.Map(err, "", "")
		}
		result = &BusinessSessionView{Session: *sess, Items: items, Slots: slots}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// merchantPlatformCity 读取商户的 platform_id 与 city_id（用于事件日志；缺失时回退到场次 city_id）。
func (s *service) merchantPlatformCity(ctx context.Context, merchantID, fallbackCityID string) (string, string) {
	m, err := s.repo.GetMerchantRow(ctx, merchantID)
	if err != nil || m == nil {
		return "", fallbackCityID
	}
	if m.CityID != "" {
		fallbackCityID = m.CityID
	}
	return m.PlatformID, fallbackCityID
}

// CancelSession 取消营业场次：对未完成订单写入全额退款记录、通知 outbox 与事件日志。
func (s *service) CancelSession(ctx context.Context, actor Actor, merchantID, id, reason string) (*BusinessSessionView, error) {
	reason = strings.TrimSpace(reason)
	if runeLen(reason) > 255 {
		return nil, validationErr("取消原因长度不能超过 255 个字符", map[string]string{"reason": "长度超出限制"})
	}
	var result *BusinessSessionView
	err := s.withWriteTx(ctx, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		sess, err := s.repo.LockSession(ctx, id)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if sess == nil || sess.MerchantID != merchantID {
			return apperr.NotFound("场次不存在")
		}
		if sess.Status == SessionStatusCancelled {
			return apperr.InvalidStateTransition(sess.Status, SessionStatusCancelled, "场次已取消")
		}
		if !CanTransitionSession(sess.Status, SessionStatusCancelled) {
			return apperr.InvalidStateTransition(sess.Status, SessionStatusCancelled, "")
		}
		now := s.now()
		before := sessionSnapshot(sess)
		bookings, err := s.repo.ListActiveBookingsForSession(ctx, id)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		platformID, cityID := s.merchantPlatformCity(ctx, merchantID, sess.CityID)
		for i := range bookings {
			b := bookings[i]
			pay, err := s.repo.GetLatestPayment(ctx, b.ID)
			if err != nil {
				return dberr.Map(err, "", "")
			}
			if pay != nil && pay.AmountFen > 0 {
				existing, err := s.repo.GetRefundByBookingAndKey(ctx, b.ID, "session_cancel:"+sess.ID+":"+b.ID)
				if err != nil {
					return dberr.Map(err, "", "")
				}
				if existing == nil {
					var reasonPtr *string
					if reason != "" {
						r := reason
						reasonPtr = &r
					}
					ref := &RefundRow{
						ID:             idgen.NewAt(now, nil),
						PaymentID:      pay.ID,
						BookingID:      b.ID,
						MerchantID:     b.MerchantID,
						Provider:       pay.Provider,
						RefundNo:       "RF" + idgen.NewAt(now, nil),
						AmountFen:      pay.AmountFen,
						Reason:         reasonPtr,
						Status:         RefundStatusSuccess,
						RequestedBy:    "system",
						ApprovedBy:     strPtr("system"),
						IdempotencyKey: "session_cancel:" + sess.ID + ":" + b.ID,
						RequestedAt:    &now,
						CompletedAt:    &now,
						CreatedAt:      now,
						UpdatedAt:      now,
					}
					if err := s.repo.CreateRefund(ctx, ref); err != nil {
						return mapWriteErr(err, "退款记录已存在", "", true)
					}
				}
			}
			if err := s.repo.UpdateBookingStatus(ctx, b.ID, BookingStatusRefunded, now, map[string]any{
				"cancelled_at": now,
				"refunded_at":  now,
			}); err != nil {
				return dberr.Map(err, "", "")
			}
			payload, _ := json.Marshal(map[string]any{
				"booking_id": b.ID, "session_id": sess.ID, "merchant_id": merchantID, "reason": reason,
			})
			if err := s.repo.EnqueueOutbox(ctx, idgen.NewAt(now, nil), "notify_session_cancelled", EntityBooking, b.ID,
				string(payload), "session_cancelled:"+sess.ID+":"+b.ID, now); err != nil {
				return dberr.Map(err, "", "")
			}
			evProps, _ := json.Marshal(map[string]any{"booking_id": b.ID, "session_id": sess.ID, "reason": reason})
			if err := s.repo.AppendEventLog(ctx, idgen.NewAt(now, nil), platformID, cityID, merchantID, b.UserID,
				"session_cancelled_notice", string(evProps), "session_cancelled_booking:"+sess.ID+":"+b.ID, now); err != nil {
				return dberr.Map(err, "", "")
			}
		}
		sess.Status = SessionStatusCancelled
		sess.CancelledAt = &now
		if reason != "" {
			sess.CancelReason = &reason
		}
		sess.Version++
		sess.UpdatedAt = now
		if err := s.repo.UpdateSession(ctx, sess); err != nil {
			return mapWriteErr(err, "场次已存在", "", false)
		}
		scopeType, scopeID := actor.merchantScope(merchantID)
		if err := audit.Record(ctx, tx, actor.event(scopeType, scopeID, "session.cancel", EntitySession, sess.ID, before, sessionSnapshot(sess))); err != nil {
			return err
		}
		props, _ := json.Marshal(map[string]any{"session_id": sess.ID, "merchant_id": merchantID, "reason": reason})
		if err := s.repo.AppendEventLog(ctx, idgen.NewAt(now, nil), platformID, cityID, merchantID, actor.ID,
			"session_cancelled", string(props), "session_cancelled:"+sess.ID+":"+itoa(sess.Version), now); err != nil {
			return dberr.Map(err, "", "")
		}
		view, err := s.loadSessionView(ctx, id)
		if err != nil {
			return err
		}
		result = &BusinessSessionView{Session: *sess, Items: view.Items, Slots: view.Slots}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// ChangeSessionLocation 变更场次地点：不修改历史 booking.location_snapshot_json，
// 写入 booking.pending_change_notice_json、outbox 通知与 event_log。
func (s *service) ChangeSessionLocation(ctx context.Context, actor Actor, merchantID, id string, in LocationInput) (*BusinessSessionView, error) {
	existing, err := s.repo.GetSessionByID(ctx, id)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	if existing == nil || existing.MerchantID != merchantID {
		return nil, apperr.NotFound("场次不存在")
	}
	fields := map[string]string{}
	addr := strings.TrimSpace(in.Address)
	if addr == "" {
		fields["address"] = "必填"
	} else if runeLen(addr) > 255 {
		fields["address"] = "长度不能超过 255 个字符"
	}
	if in.Lat != nil && (*in.Lat < -90 || *in.Lat > 90) {
		fields["lat"] = "范围 -90 到 90"
	}
	if in.Lng != nil && (*in.Lng < -180 || *in.Lng > 180) {
		fields["lng"] = "范围 -180 到 180"
	}
	reason := ""
	if in.Reason != nil {
		reason = strings.TrimSpace(*in.Reason)
		if runeLen(reason) > 255 {
			fields["reason"] = "长度不能超过 255 个字符"
		}
	}
	if len(fields) > 0 {
		return nil, validationErr("地点变更参数校验失败", fields)
	}
	now := s.now()
	var result *BusinessSessionView
	err = s.withWriteTx(ctx, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		sess, err := s.repo.LockSession(ctx, id)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if sess == nil || sess.MerchantID != merchantID {
			return apperr.NotFound("场次不存在")
		}
		if !CanTransitionSessionLocation(sess.Status) {
			return apperr.InvalidStateTransition(sess.Status, sess.Status, "当前状态的场次不支持变更地点")
		}
		before := sessionSnapshot(sess)
		oldAddress, oldLat, oldLng := sess.Address, sess.Lat, sess.Lng
		sess.Address = &addr
		sess.Lat = in.Lat
		sess.Lng = in.Lng
		sess.Version++
		sess.UpdatedAt = now
		if err := s.repo.UpdateSession(ctx, sess); err != nil {
			return mapWriteErr(err, "场次已存在", "", false)
		}
		if sess.Status == SessionStatusPublished {
			bookings, err := s.repo.ListActiveBookingsForSession(ctx, id)
			if err != nil {
				return dberr.Map(err, "", "")
			}
			notice, _ := json.Marshal(map[string]any{
				"changed_at":               now,
				"reason":                   reason,
				"session_id":               sess.ID,
				"session_version":          sess.Version,
				"requires_acknowledgement": true,
				"before":                   map[string]any{"address": oldAddress, "lat": oldLat, "lng": oldLng},
				"after":                    map[string]any{"address": addr, "lat": in.Lat, "lng": in.Lng},
			})
			platformID, cityID := s.merchantPlatformCity(ctx, merchantID, sess.CityID)
			for _, b := range bookings {
				if err := s.repo.SetBookingPendingChangeNotice(ctx, b.ID, notice, now); err != nil {
					return dberr.Map(err, "", "")
				}
				payload, _ := json.Marshal(map[string]any{
					"booking_id": b.ID, "session_id": sess.ID, "merchant_id": merchantID,
					"address": addr, "reason": reason, "requires_acknowledgement": true,
				})
				if err := s.repo.EnqueueOutbox(ctx, idgen.NewAt(now, nil), "notify_session_changed", EntityBooking, b.ID,
					string(payload), "session_location_change:"+sess.ID+":"+b.ID+":"+itoa(sess.Version), now); err != nil {
					return dberr.Map(err, "", "")
				}
				// T10：商户变更地点，对已支付的有效订单自动全额原路退还订金（系统发起、自动通过）。
				if b.Status == BookingStatusPaid || b.Status == BookingStatusConfirmed {
					pay, err := s.repo.GetLatestPayment(ctx, b.ID)
					if err != nil {
						return dberr.Map(err, "", "")
					}
					if pay != nil && (pay.Status == PaymentStatusPaid || pay.Status == PaymentStatusPartiallyRefunded) {
						activeRefunded, err := s.repo.SumActiveRefundFen(ctx, b.ID)
						if err != nil {
							return dberr.Map(err, "", "")
						}
						remaining := pay.AmountFen - activeRefunded
						if remaining > 0 {
							if err := s.ReleaseBookingInventory(ctx, b.ID); err != nil {
								return err
							}
							reasonText := "商户变更场次地点，自动全额退还订金"
							refundNow := now
							ref := &RefundRow{
								ID:             idgen.NewAt(now, nil),
								PaymentID:      pay.ID,
								BookingID:      b.ID,
								MerchantID:     merchantID,
								Provider:       pay.Provider,
								RefundNo:       "RF" + idgen.NewAt(now, nil),
								AmountFen:      remaining,
								Reason:         &reasonText,
								Status:         RefundStatusPending,
								RequestedBy:    "system",
								RequestedAt:    &refundNow,
								IdempotencyKey: "session_location_refund:" + sess.ID + ":" + b.ID + ":" + itoa(sess.Version),
								CreatedAt:      now,
								UpdatedAt:      now,
							}
							autoApproved := "system"
							ref.ApprovedBy = &autoApproved
							if err := s.repo.CreateRefund(ctx, ref); err != nil {
								return mapWriteErr(err, "退款记录已存在", "", true)
							}
							refundPayload, _ := json.Marshal(map[string]any{
								"refund_id": ref.ID, "booking_id": b.ID, "payment_id": pay.ID, "amount_fen": remaining,
							})
							if err := s.repo.EnqueueOutbox(ctx, idgen.NewAt(now, nil), "refund.execute", EntityRefund, ref.ID,
								string(refundPayload), "refund.execute:"+ref.ID, now); err != nil {
								return dberr.Map(err, "", "")
							}
							if err := s.repo.UpdateBookingStatus(ctx, b.ID, BookingStatusRefundPending, now, map[string]any{
								"refund_from_status": b.Status,
							}); err != nil {
								return dberr.Map(err, "", "")
							}
							refProps, _ := json.Marshal(map[string]any{
								"booking_id": b.ID, "refund_id": ref.ID, "amount_fen": remaining,
								"reason": reasonText, "session_id": sess.ID,
							})
							if err := s.repo.AppendEventLog(ctx, idgen.NewAt(now, nil), platformID, cityID, merchantID, b.UserID,
								"booking_refund_requested", string(refProps), "refund_request:"+b.ID+":session_location:"+itoa(sess.Version), now); err != nil {
								return dberr.Map(err, "", "")
							}
						}
					}
				}
				evProps, _ := json.Marshal(map[string]any{
					"booking_id": b.ID, "session_id": sess.ID, "session_version": sess.Version,
					"before_address": oldAddress, "after_address": addr, "reason": reason,
				})
				if err := s.repo.AppendEventLog(ctx, idgen.NewAt(now, nil), platformID, cityID, merchantID, b.UserID,
					"session_location_changed", string(evProps), "session_location_changed:"+sess.ID+":"+b.ID+":"+itoa(sess.Version), now); err != nil {
					return dberr.Map(err, "", "")
				}
			}
		}
		scopeType, scopeID := actor.merchantScope(merchantID)
		if err := audit.Record(ctx, tx, actor.event(scopeType, scopeID, "session.location_change", EntitySession, sess.ID, before, sessionSnapshot(sess))); err != nil {
			return err
		}
		view, err := s.loadSessionView(ctx, id)
		if err != nil {
			return err
		}
		result = &BusinessSessionView{Session: *sess, Items: view.Items, Slots: view.Slots}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// CanTransitionSessionLocation 判断场次是否允许变更地点（草稿/已发布可改；已取消/已结束不可）。
func CanTransitionSessionLocation(status string) bool {
	return status == SessionStatusDraft || status == SessionStatusPublished
}

// UpdateSessionMenuItem 局部更新场次菜单项（价格/容量/售罄/上下架）。
// 使用 FOR UPDATE 行锁；库存唯一事实源为 session_menu_item。
func (s *service) UpdateSessionMenuItem(ctx context.Context, actor Actor, merchantID, id string, patch MenuItemPatch) (*SessionMenuItem, error) {
	// 资源存在性优先（404），随后校验字段。
	existing, err := s.repo.GetSessionMenuItemByID(ctx, id)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	if existing == nil || existing.MerchantID != merchantID {
		return nil, apperr.NotFound("场次菜品不存在")
	}
	fields := map[string]string{}
	if patch.PriceFen != nil && *patch.PriceFen < 0 {
		fields["price_fen"] = "不能小于 0"
	}
	if patch.TotalQty != nil && *patch.TotalQty < 0 {
		fields["total_qty"] = "不能小于 0"
	}
	if patch.Status != nil {
		st := strings.TrimSpace(*patch.Status)
		if st != MenuItemStatusActive && st != MenuItemStatusInactive {
			fields["status"] = "仅支持 active / inactive"
		} else {
			patch.Status = &st
		}
	}
	if len(fields) > 0 {
		return nil, validationErr("场次菜品参数校验失败", fields)
	}
	var updated *SessionMenuItem
	err = s.withWriteTx(ctx, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		it, err := s.repo.LockSessionMenuItem(ctx, id)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if it == nil || it.MerchantID != merchantID {
			return apperr.NotFound("场次菜品不存在")
		}
		before := menuItemSnapshot(it)
		if patch.PriceFen != nil {
			it.PriceFen = *patch.PriceFen
		}
		if patch.TotalQty != nil {
			if *patch.TotalQty < it.SoldQty {
				return validationErr("容量不能小于已售数量", map[string]string{"total_qty": "不能小于已售数量"})
			}
			it.Capacity = *patch.TotalQty
		}
		if patch.Status != nil {
			it.Status = *patch.Status
		}
		if patch.IsSoldOut != nil {
			if !*patch.IsSoldOut && it.SoldQty >= it.Capacity {
				return validationErr("已无剩余库存，无法取消售罄", map[string]string{"is_sold_out": "剩余库存为 0 时不能取消售罄"})
			}
			it.IsSoldOut = *patch.IsSoldOut
		}
		if it.SoldQty >= it.Capacity {
			it.IsSoldOut = true
		}
		it.UpdatedAt = s.now()
		if err := s.repo.UpdateSessionMenuItem(ctx, it); err != nil {
			return mapWriteErr(err, "场次菜品已存在", "", false)
		}
		scopeType, scopeID := actor.merchantScope(merchantID)
		if err := audit.Record(ctx, tx, actor.event(scopeType, scopeID, "session_menu_item.update", EntitySessionMenuItem, it.ID, before, menuItemSnapshot(it))); err != nil {
			return err
		}
		updated = it
		return nil
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

func menuItemSnapshot(it *SessionMenuItem) map[string]any {
	return map[string]any{
		"id":          it.ID,
		"session_id":  it.SessionID,
		"dish_id":     it.DishID,
		"price_fen":   it.PriceFen,
		"capacity":    it.Capacity,
		"sold_qty":    it.SoldQty,
		"is_sold_out": it.IsSoldOut,
		"status":      it.Status,
	}
}

// ListTimeSlots 查询商户时段（sessionID 可选）。
func (s *service) ListTimeSlots(ctx context.Context, actor Actor, merchantID string, sessionID *string) ([]TimeSlot, error) {
	if sessionID != nil {
		sid := strings.TrimSpace(*sessionID)
		if sid == "" {
			sessionID = nil
		} else {
			sess, err := s.repo.GetSessionByID(ctx, sid)
			if err != nil {
				return nil, dberr.Map(err, "", "")
			}
			if sess == nil || sess.MerchantID != merchantID {
				return nil, apperr.NotFound("场次不存在")
			}
			sessionID = &sid
		}
	}
	rows, err := s.repo.ListTimeSlots(ctx, merchantID, sessionID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	if rows == nil {
		rows = []TimeSlot{}
	}
	return rows, nil
}

// UpdateTimeSlots 批量更新时段容量/状态：按主键升序 FOR UPDATE 加锁，避免死锁。
func (s *service) UpdateTimeSlots(ctx context.Context, actor Actor, merchantID string, patches []TimeSlotPatch) ([]TimeSlot, error) {
	if len(patches) == 0 {
		return nil, validationErr("至少需要提供 1 个时段更新", map[string]string{"items": "不能为空"})
	}
	fields := map[string]string{}
	seen := map[string]bool{}
	for i := range patches {
		patches[i].ID = strings.TrimSpace(patches[i].ID)
		prefix := "items[" + itoa(i) + "]"
		if patches[i].ID == "" {
			fields[prefix+".id"] = "必填"
		} else if seen[patches[i].ID] {
			fields[prefix+".id"] = "时段重复"
		}
		seen[patches[i].ID] = true
		if patches[i].Capacity != nil && *patches[i].Capacity < 0 {
			fields[prefix+".capacity"] = "不能小于 0"
		}
		if patches[i].Status != nil {
			st := strings.TrimSpace(*patches[i].Status)
			switch st {
			case SlotStatusActive, SlotStatusFull, SlotStatusClosed:
				patches[i].Status = &st
			default:
				fields[prefix+".status"] = "仅支持 active / full / closed"
			}
		}
		if patches[i].Capacity == nil && patches[i].Status == nil {
			fields[prefix] = "至少提供 capacity 或 status"
		}
	}
	if len(fields) > 0 {
		return nil, validationErr("时段更新参数校验失败", fields)
	}
	ids := make([]string, 0, len(patches))
	for _, p := range patches {
		ids = append(ids, p.ID)
	}
	var out []TimeSlot
	err := s.withWriteTx(ctx, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		rows, err := s.repo.LockTimeSlotsByIDs(ctx, ids)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if len(rows) != len(ids) {
			return apperr.NotFound("时段不存在")
		}
		byID := map[string]*TimeSlot{}
		for i := range rows {
			if rows[i].MerchantID != merchantID {
				return apperr.NotFound("时段不存在")
			}
			byID[rows[i].ID] = &rows[i]
		}
		before := make([]map[string]any, 0, len(rows))
		for _, p := range patches {
			sl := byID[p.ID]
			before = append(before, map[string]any{"id": sl.ID, "capacity": sl.Capacity, "status": sl.Status})
			if p.Capacity != nil {
				if *p.Capacity < sl.ReservedQty {
					return validationErr("时段容量不能小于已预订数量", map[string]string{"id": sl.ID, "capacity": "不能小于已预订数量"})
				}
				sl.Capacity = *p.Capacity
			}
			if p.Status != nil {
				sl.Status = *p.Status
			}
			if sl.Status == SlotStatusActive && sl.Capacity <= sl.ReservedQty {
				sl.Status = SlotStatusFull
			}
			sl.UpdatedAt = s.now()
			if err := s.repo.UpdateTimeSlot(ctx, sl); err != nil {
				return mapWriteErr(err, "时段已存在", "", false)
			}
		}
		after := make([]map[string]any, 0, len(rows))
		for i := range rows {
			after = append(after, map[string]any{"id": rows[i].ID, "capacity": rows[i].Capacity, "status": rows[i].Status})
		}
		scopeType, scopeID := actor.merchantScope(merchantID)
		if err := audit.Record(ctx, tx, actor.event(scopeType, scopeID, "time_slot.batch_update", EntityTimeSlot, ids[0], before, after)); err != nil {
			return err
		}
		out = rows
		return nil
	})
	if err != nil {
		return nil, err
	}
	if out == nil {
		out = []TimeSlot{}
	}
	return out, nil
}

// GetPrepSummary 备菜汇总：按场次菜单项与时段汇总已售数量、订单数与就餐人数。
func (s *service) GetPrepSummary(ctx context.Context, actor Actor, merchantID, id string) (*PrepSummaryView, error) {
	sess, err := s.repo.GetSessionByID(ctx, id)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	if sess == nil || sess.MerchantID != merchantID {
		return nil, apperr.NotFound("场次不存在")
	}
	items, err := s.repo.ListSessionMenuItems(ctx, []string{id})
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	sold, err := s.repo.SessionItemSoldQty(ctx, id)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	slots, err := s.repo.ListTimeSlotsBySession(ctx, id)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	slotSummary, err := s.repo.SessionSlotSummary(ctx, id)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	return &PrepSummaryView{
		SessionID:   id,
		Items:       items,
		ItemSold:    sold,
		Slots:       slots,
		SlotSummary: slotSummary,
		GeneratedAt: s.now(),
	}, nil
}

// AdjustSessionMenuItemSoldQty 调整场次菜品已售数量（delta 正数占用库存，负数释放库存）。
// 使用 FOR UPDATE 锁定 session_menu_item 行；超卖返回 STOCK_INSUFFICIENT；售罄后不可再预订。
// 由 T10 下单/取消/退款/过期流程在自身事务内调用（ctx 携带事务时复用该事务）。
// ReleaseBookingInventory 幂等释放订单占用的库存与时段。
// 通过 booking.inventory_released_at 标记确保同一订单只释放一次（取消/过期/退款等在各自事务内调用）。
func (s *service) ReleaseBookingInventory(ctx context.Context, bookingID string) error {
	run := func(ctx context.Context) error {
		released, err := s.repo.MarkBookingInventoryReleased(ctx, bookingID, s.now())
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if !released {
			return nil
		}
		items, err := s.repo.ListBookingItemsForRelease(ctx, bookingID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		for _, it := range items {
			if _, err := s.AdjustSessionMenuItemSoldQty(ctx, it.SessionMenuItemID, -it.Qty); err != nil {
				return err
			}
		}
		slotID, err := s.repo.GetBookingSlotID(ctx, bookingID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if slotID != nil && *slotID != "" {
			if _, err := s.ReserveTimeSlot(ctx, *slotID, -1); err != nil {
				return err
			}
		}
		return nil
	}
	if db.TxFrom(ctx) != nil {
		return run(ctx)
	}
	return s.withWriteTx(ctx, func(tx *gorm.DB) error {
		return run(db.TxContext(ctx, tx))
	})
}

func (s *service) AdjustSessionMenuItemSoldQty(ctx context.Context, sessionMenuItemID string, delta int) (*SessionMenuItem, error) {
	if delta == 0 {
		it, err := s.repo.GetSessionMenuItemByID(ctx, sessionMenuItemID)
		if err != nil {
			return nil, dberr.Map(err, "", "")
		}
		if it == nil {
			return nil, apperr.NotFound("场次菜品不存在")
		}
		return it, nil
	}
	run := func(ctx context.Context) (*SessionMenuItem, error) {
		it, err := s.repo.LockSessionMenuItem(ctx, sessionMenuItemID)
		if err != nil {
			return nil, dberr.Map(err, "", "")
		}
		if it == nil {
			return nil, apperr.NotFound("场次菜品不存在")
		}
		now := s.now()
		if delta > 0 {
			if it.Status != MenuItemStatusActive {
				return nil, apperr.StockInsufficient("菜品已下架，无法预订")
			}
			if it.IsSoldOut || it.SoldQty+delta > it.Capacity {
				return nil, apperr.StockInsufficient("库存不足")
			}
			it.SoldQty += delta
			if it.SoldQty >= it.Capacity {
				it.IsSoldOut = true
			}
		} else {
			it.SoldQty += delta
			if it.SoldQty < 0 {
				it.SoldQty = 0
			}
			// 释放库存后若仍有可售名额，自动解除售罄标记（便于取消/超时释放后重新预订）。
			if it.SoldQty < it.Capacity {
				it.IsSoldOut = false
			}
		}
		it.UpdatedAt = now
		if err := s.repo.UpdateSessionMenuItem(ctx, it); err != nil {
			return nil, mapWriteErr(err, "场次菜品更新冲突", "", true)
		}
		return it, nil
	}
	// 已处于事务内则直接复用事务（由调用方保证原子性）；否则开启写事务。
	if db.TxFrom(ctx) != nil {
		return run(ctx)
	}
	var out *SessionMenuItem
	err := s.withWriteTx(ctx, func(tx *gorm.DB) error {
		it, err := run(db.TxContext(ctx, tx))
		if err != nil {
			return err
		}
		out = it
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ReserveTimeSlot 调整时段已预订数量（delta 正数占用 1 个订单名额，负数释放）。
// 使用 FOR UPDATE 锁定 time_slot 行；容量按订单维度计数；满额返回 SLOT_FULL。
func (s *service) ReserveTimeSlot(ctx context.Context, slotID string, delta int) (*TimeSlot, error) {
	if delta == 0 {
		sl, err := s.repo.GetTimeSlotByID(ctx, slotID)
		if err != nil {
			return nil, dberr.Map(err, "", "")
		}
		if sl == nil {
			return nil, apperr.NotFound("时段不存在")
		}
		return sl, nil
	}
	run := func(ctx context.Context) (*TimeSlot, error) {
		sl, err := s.repo.LockTimeSlot(ctx, slotID)
		if err != nil {
			return nil, dberr.Map(err, "", "")
		}
		if sl == nil {
			return nil, apperr.NotFound("时段不存在")
		}
		now := s.now()
		if delta > 0 {
			if sl.Status != SlotStatusActive {
				return nil, apperr.SlotFull("时段不可预订")
			}
			if sl.ReservedQty+delta > sl.Capacity {
				return nil, apperr.SlotFull("时段已满")
			}
			sl.ReservedQty += delta
			if sl.ReservedQty >= sl.Capacity {
				sl.Status = SlotStatusFull
			}
		} else {
			sl.ReservedQty += delta
			if sl.ReservedQty < 0 {
				sl.ReservedQty = 0
			}
			if sl.Status == SlotStatusFull && sl.ReservedQty < sl.Capacity {
				sl.Status = SlotStatusActive
			}
		}
		sl.UpdatedAt = now
		if err := s.repo.UpdateTimeSlot(ctx, sl); err != nil {
			return nil, mapWriteErr(err, "时段更新冲突", "", true)
		}
		return sl, nil
	}
	if db.TxFrom(ctx) != nil {
		return run(ctx)
	}
	var out *TimeSlot
	err := s.withWriteTx(ctx, func(tx *gorm.DB) error {
		sl, err := run(db.TxContext(ctx, tx))
		if err != nil {
			return err
		}
		out = sl
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ---- 公开查询 ----

// merchantCity 读取商户所在城市的时区与营业日切换点；缺城市时回退默认值。
func (s *service) merchantCity(ctx context.Context, cityID string) (string, int) {
	c, err := s.repo.GetCityRow(ctx, cityID)
	if err != nil || c == nil {
		return fallbackTimezone, defaultBusinessDayCutoffHours
	}
	tz := strings.TrimSpace(c.Timezone)
	if tz == "" {
		tz = fallbackTimezone
	}
	return tz, c.BusinessDayCutoffHours
}

// GetMerchantToday 商户今日主页：按城市时区与营业日切换点取当日已发布场次（无则 session=null、next_session 为最近待开场）。
func (s *service) GetMerchantToday(ctx context.Context, merchantID string) (*MerchantTodayView, error) {
	m, err := s.requireActiveMerchant(ctx, merchantID)
	if err != nil {
		return nil, err
	}
	tz, cutoff := s.merchantCity(ctx, m.CityID)
	now := s.now()
	day := computeBusinessDay(now, tz, cutoff)
	sess, err := s.repo.PublishedSessionOnDay(ctx, merchantID, day)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	view := &MerchantTodayView{Merchant: *m, Rule: defaultRuleSnapshot(), Items: []SessionMenuItem{}, Slots: []TimeSlot{}}
	var next *BusinessSession
	if sess != nil {
		items, err := s.repo.ListSessionMenuItems(ctx, []string{sess.ID})
		if err != nil {
			return nil, dberr.Map(err, "", "")
		}
		slots, err := s.repo.ListTimeSlotsBySession(ctx, sess.ID)
		if err != nil {
			return nil, dberr.Map(err, "", "")
		}
		if items == nil {
			items = []SessionMenuItem{}
		}
		if slots == nil {
			slots = []TimeSlot{}
		}
		view.Session = sess
		view.Items = items
		view.Slots = slots
		if rs, ok := parseRuleSnapshot(sess.RuleSnapshotJSON); ok {
			view.Rule = rs
		}
		next, err = s.repo.NextPublishedSession(ctx, merchantID, sess.StartAt.Add(time.Second))
		if err != nil {
			return nil, dberr.Map(err, "", "")
		}
	} else {
		next, err = s.repo.NextPublishedSession(ctx, merchantID, now)
		if err != nil {
			return nil, dberr.Map(err, "", "")
		}
	}
	view.Next = next
	return view, nil
}

// ListPublicSessions 公开查询商户已发布场次（分页）。
func (s *service) ListPublicSessions(ctx context.Context, merchantID string, from, to *time.Time, page Page) ([]BusinessSession, int64, error) {
	if _, err := s.requireActiveMerchant(ctx, merchantID); err != nil {
		return nil, 0, err
	}
	rows, total, err := s.repo.ListSessions(ctx, SessionFilter{
		MerchantID:    merchantID,
		From:          from,
		To:            to,
		PublishedOnly: true,
	}, page.Offset(), page.Limit())
	if err != nil {
		return nil, 0, dberr.Map(err, "", "")
	}
	return rows, total, nil
}

// GetPublicSession 公开查询单个已发布场次（含菜单项与时段）。
func (s *service) GetPublicSession(ctx context.Context, merchantID, sessionID string) (*BusinessSessionView, error) {
	if _, err := s.requireActiveMerchant(ctx, merchantID); err != nil {
		return nil, err
	}
	sess, err := s.repo.GetSessionByID(ctx, sessionID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	if sess == nil || sess.MerchantID != merchantID || sess.Status != SessionStatusPublished {
		return nil, apperr.NotFound("场次不存在")
	}
	view, err := s.loadSessionView(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	view.Session = *sess
	return view, nil
}

// ---- 订单变更确认与退款触发 ----

// AcknowledgeBookingChange 顾客确认已知悉场次变更：清空 pending_change_notice_json 并记录事件。
func (s *service) AcknowledgeBookingChange(ctx context.Context, actor Actor, bookingID string) (*BookingView, error) {
	var out *BookingView
	err := s.withWriteTx(ctx, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		b, err := s.repo.GetBookingByID(ctx, bookingID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if b == nil {
			return apperr.NotFound("订单不存在")
		}
		if b.UserID != actor.ID {
			return apperr.Forbidden("没有操作权限")
		}
		now := s.now()
		if len(b.PendingChangeNoticeJSON) > 0 {
			if err := s.repo.ClearBookingPendingChangeNotice(ctx, bookingID, now); err != nil {
				return dberr.Map(err, "", "")
			}
		}
		evProps, _ := json.Marshal(map[string]any{"booking_id": b.ID, "session_id": b.SessionID})
		if err := s.repo.AppendEventLog(ctx, idgen.NewAt(now, nil), "", b.CityID, b.MerchantID, actor.ID,
			"booking_change_acknowledged", string(evProps), "booking_change_ack:"+b.ID+":"+strconv.FormatInt(b.UpdatedAt.UnixMilli(), 10), now); err != nil {
			return dberr.Map(err, "", "")
		}
		latest, err := s.repo.GetBookingByID(ctx, bookingID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if latest != nil {
			b = latest
		}
		b.PendingChangeNoticeJSON = nil
		if b.UpdatedAt.Before(now) {
			b.UpdatedAt = now
		}
		items, err := s.repo.ListBookingItems(ctx, bookingID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		out = &BookingView{Booking: *b, Items: items}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// RequestBookingRefund 触发订单退款（退款执行由 T10 提供；本接口写入 refund 记录并将订单置为 refund_pending）。
func (s *service) RequestBookingRefund(ctx context.Context, actor Actor, bookingID string, in RefundInput, isAdmin bool, access *RefundAccess) (*RefundBookingView, error) {
	if in.AmountFen != nil && *in.AmountFen <= 0 {
		return nil, validationErr("退款金额必须大于 0", map[string]string{"amount_fen": "必须大于 0"})
	}
	reason := ""
	if in.Reason != nil {
		reason = strings.TrimSpace(*in.Reason)
		if runeLen(reason) > 255 {
			return nil, validationErr("退款原因长度不能超过 255 个字符", map[string]string{"reason": "长度超出限制"})
		}
	}
	var out *RefundBookingView
	err := s.withWriteTx(ctx, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		b, err := s.repo.GetBookingByID(ctx, bookingID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if b == nil {
			return apperr.NotFound("订单不存在")
		}
		allowed := isAdmin || (actor.ID != "" && b.UserID == actor.ID) ||
			(access != nil && access.MerchantID == b.MerchantID && access.IsOwner)
		if !allowed {
			return apperr.Forbidden("没有操作权限")
		}
		// T10 规则：已核销订单仅平台管理员可发起退款（且必须留审计），商户/顾客不可直接退款。
		if b.Status == BookingStatusRedeemed && !isAdmin {
			return apperr.Forbidden("已核销订单仅平台管理员可退款")
		}
		key := strings.TrimSpace(in.IdempotencyKey)
		if key == "" {
			key = idgen.New()
		}
		now := s.now()
		items, err := s.repo.ListBookingItems(ctx, bookingID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if existing, err := s.repo.GetRefundByBookingAndKey(ctx, bookingID, key); err != nil {
			return dberr.Map(err, "", "")
		} else if existing != nil {
			// 幂等重放：金额/原因一致则返回首次退款结果，不一致返回 409。
			amount := existing.AmountFen
			if in.AmountFen != nil {
				amount = *in.AmountFen
			}
			existReason := derefStr(existing.Reason)
			if amount != existing.AmountFen || reason != existReason {
				return apperr.IdempotencyConflict("")
			}
			out = &RefundBookingView{Booking: *b, Items: items, Refund: *existing}
			return nil
		}
		pay, err := s.repo.GetLatestPayment(ctx, bookingID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if pay == nil || pay.AmountFen <= 0 {
			return apperr.Conflict("订单无可退款支付记录")
		}
		if !CanTransitionBooking(b.Status, BookingStatusRefundPending) {
			return apperr.InvalidStateTransition(b.Status, BookingStatusRefundPending, "")
		}
		already, err := s.repo.SumActiveRefundFen(ctx, bookingID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		amount := pay.AmountFen - already
		if in.AmountFen != nil {
			amount = *in.AmountFen
		}
		if amount <= 0 {
			return validationErr("退款金额必须大于 0", map[string]string{"amount_fen": "已无剩余可退金额"})
		}
		if amount > pay.AmountFen-already {
			return validationErr("退款金额超过可退金额", map[string]string{"amount_fen": "超过可退金额"})
		}
		var reasonPtr *string
		if reason != "" {
			r := reason
			reasonPtr = &r
		}
		reqBy := actor.ID
		if reqBy == "" {
			reqBy = "system"
		}
		ref := &RefundRow{
			ID:             idgen.NewAt(now, nil),
			PaymentID:      pay.ID,
			BookingID:      bookingID,
			MerchantID:     b.MerchantID,
			Provider:       pay.Provider,
			RefundNo:       "RF" + idgen.NewAt(now, nil),
			AmountFen:      amount,
			Reason:         reasonPtr,
			Status:         RefundStatusPending,
			RequestedBy:    reqBy,
			IdempotencyKey: key,
			RequestedAt:    &now,
			CreatedAt:      now,
			UpdatedAt:      now,
		}
		if err := s.repo.CreateRefund(ctx, ref); err != nil {
			return mapWriteErr(err, "退款记录已存在", "", true)
		}
		// T10：未核销订单（paid/confirmed）进入退款流程时释放库存/时段；已核销/爽约不释放。
		refundExtra := map[string]any{}
		if b.Status == BookingStatusPaid || b.Status == BookingStatusConfirmed {
			if err := s.ReleaseBookingInventory(ctx, bookingID); err != nil {
				return err
			}
			refundExtra["refund_from_status"] = b.Status
		}
		// T10：写入 refund.execute outbox 任务，由 worker 调用支付渠道执行退款。
		refundPayload, _ := json.Marshal(map[string]any{
			"refund_id": ref.ID, "booking_id": bookingID, "payment_id": ref.PaymentID, "amount_fen": amount,
		})
		if err := s.repo.EnqueueOutbox(ctx, idgen.NewAt(now, nil), "refund.execute", EntityRefund, ref.ID,
			string(refundPayload), "refund.execute:"+ref.ID, now); err != nil {
			return dberr.Map(err, "", "")
		}
		if err := s.repo.UpdateBookingStatus(ctx, bookingID, BookingStatusRefundPending, now, refundExtra); err != nil {
			return dberr.Map(err, "", "")
		}
		evProps, _ := json.Marshal(map[string]any{
			"booking_id": bookingID, "refund_id": ref.ID, "amount_fen": amount, "reason": reason,
		})
		if err := s.repo.AppendEventLog(ctx, idgen.NewAt(now, nil), "", b.CityID, b.MerchantID, actor.ID,
			"booking_refund_requested", string(evProps), "refund_request:"+bookingID+":"+key, now); err != nil {
			return dberr.Map(err, "", "")
		}
		scopeType, scopeID := ScopeMerchant, b.MerchantID
		if err := audit.Record(ctx, tx, actor.event(scopeType, scopeID, "booking.refund_request", EntityRefund, ref.ID, nil, map[string]any{
			"booking_id": bookingID, "amount_fen": amount, "status": ref.Status,
		})); err != nil {
			return err
		}
		updated, err := s.repo.GetBookingByID(ctx, bookingID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if updated != nil {
			b = updated
		}
		out = &RefundBookingView{Booking: *b, Items: items, Refund: *ref}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ---- 时段更新请求体解析 ----

// parseTimeSlotPatches 解析 PATCH /v1/merchant/time-slots 请求体。
// 支持数组 [...]、{"items":[...]}、{"slots":[...]} 三种形态；空对象/空体/非法 JSON 返回 400。
func parseTimeSlotPatches(body []byte) ([]TimeSlotPatch, *apperr.E) {
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		return nil, validationErr("请求体不能为空", nil)
	}
	var rawList []json.RawMessage
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal([]byte(trimmed), &rawList); err != nil {
			return nil, validationErr("请求体不是合法 JSON 数组", nil)
		}
	} else if strings.HasPrefix(trimmed, "{") {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
			return nil, validationErr("请求体不是合法 JSON", nil)
		}
		listRaw, ok := obj["items"]
		if !ok {
			listRaw, ok = obj["slots"]
		}
		if !ok {
			return nil, validationErr("缺少时段列表（items 或 slots）", map[string]string{"items": "必填"})
		}
		if err := json.Unmarshal(listRaw, &rawList); err != nil {
			return nil, validationErr("items 必须为数组", map[string]string{"items": "必须为数组"})
		}
	} else {
		return nil, validationErr("请求体必须为 JSON 对象或数组", nil)
	}
	if len(rawList) == 0 {
		return nil, validationErr("至少需要提供 1 个时段更新", map[string]string{"items": "不能为空"})
	}
	out := make([]TimeSlotPatch, 0, len(rawList))
	for i, raw := range rawList {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(raw, &obj); err != nil {
			return nil, validationErr("时段项必须为对象", map[string]string{"items[" + itoa(i) + "]": "必须为对象"})
		}
		var p TimeSlotPatch
		if idRaw, ok := obj["id"]; ok {
			if err := json.Unmarshal(idRaw, &p.ID); err != nil {
				return nil, validationErr("时段 ID 必须为字符串", map[string]string{"items[" + itoa(i) + "].id": "必须为字符串"})
			}
		}
		if idRaw, ok := obj["slot_id"]; ok && p.ID == "" {
			if err := json.Unmarshal(idRaw, &p.ID); err != nil {
				return nil, validationErr("时段 ID 必须为字符串", map[string]string{"items[" + itoa(i) + "].slot_id": "必须为字符串"})
			}
		}
		if capRaw, ok := obj["capacity"]; ok && strings.TrimSpace(string(capRaw)) != "null" {
			var c int
			if err := json.Unmarshal(capRaw, &c); err != nil {
				return nil, validationErr("capacity 必须为整数", map[string]string{"items[" + itoa(i) + "].capacity": "必须为整数"})
			}
			p.Capacity = &c
		}
		if stRaw, ok := obj["status"]; ok && strings.TrimSpace(string(stRaw)) != "null" {
			var st string
			if err := json.Unmarshal(stRaw, &st); err != nil {
				return nil, validationErr("status 必须为字符串", map[string]string{"items[" + itoa(i) + "].status": "必须为字符串"})
			}
			p.Status = &st
		}
		out = append(out, p)
	}
	return out, nil
}
