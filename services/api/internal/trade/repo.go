package trade

import (
	"context"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
)

// Repo 封装 trade 模块的数据库访问；事务内调用时自动复用 ctx 中的事务连接。
// T09 拥有的四张表（dish/business_session/session_menu_item/time_slot）用 GORM 访问；
// T10/T11 尚待建立的表（booking/booking_item/payment/refund/outbox_task/event_log）
// 通过表存在性守卫的原始 SQL 访问，缺表时安全降级。
type Repo struct {
	db *gorm.DB

	tableMu    sync.RWMutex
	tableCache map[string]bool
}

// NewRepo 构造仓储。
func NewRepo(gdb *gorm.DB) *Repo {
	return &Repo{db: gdb, tableCache: map[string]bool{}}
}

func (r *Repo) conn(ctx context.Context) *gorm.DB {
	return db.Conn(ctx, r.db)
}

// ---- 表存在性守卫 ----

// tableExists 查询当前库中是否存在指定表，并缓存结果以避免同一进程内重复探测。
func (r *Repo) tableExists(ctx context.Context, name string) (bool, error) {
	r.tableMu.RLock()
	v, ok := r.tableCache[name]
	r.tableMu.RUnlock()
	if ok {
		return v, nil
	}
	var n int64
	if err := r.conn(ctx).Raw(
		"SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = ?",
		name,
	).Scan(&n).Error; err != nil {
		return false, err
	}
	exists := n > 0
	r.tableMu.Lock()
	r.tableCache[name] = exists
	r.tableMu.Unlock()
	return exists, nil
}

// InvalidateTableCache 清空表存在性缓存（集成测试重置库结构后调用）。
func (r *Repo) InvalidateTableCache() {
	r.tableMu.Lock()
	r.tableCache = map[string]bool{}
	r.tableMu.Unlock()
}

// ---- dish ----

// CreateDish 插入菜品。
func (r *Repo) CreateDish(ctx context.Context, d *Dish) error {
	return r.conn(ctx).Create(d).Error
}

// GetDishByID 按主键查询菜品（不存在返回 nil, nil）。
func (r *Repo) GetDishByID(ctx context.Context, id string) (*Dish, error) {
	var d Dish
	err := r.conn(ctx).Where("id = ?", id).First(&d).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// ListDishes 分页查询商户菜品库。
func (r *Repo) ListDishes(ctx context.Context, merchantID string, offset, limit int) ([]Dish, int64, error) {
	q := r.conn(ctx).Model(&Dish{}).Where("merchant_id = ?", merchantID)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []Dish
	err := q.Order("created_at ASC, id ASC").Offset(offset).Limit(limit).Find(&rows).Error
	if err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// UpdateDish 更新菜品。
func (r *Repo) UpdateDish(ctx context.Context, d *Dish) error {
	return r.conn(ctx).Save(d).Error
}

// ---- business_session ----

// CreateSession 插入场次。
func (r *Repo) CreateSession(ctx context.Context, s *BusinessSession) error {
	return r.conn(ctx).Create(s).Error
}

// GetSessionByID 按主键查询场次（不存在返回 nil, nil）。
func (r *Repo) GetSessionByID(ctx context.Context, id string) (*BusinessSession, error) {
	var s BusinessSession
	err := r.conn(ctx).Where("id = ?", id).First(&s).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// LockSession 以 FOR UPDATE 锁定场次行并返回（不存在返回 nil, nil）。
func (r *Repo) LockSession(ctx context.Context, id string) (*BusinessSession, error) {
	var s BusinessSession
	err := r.conn(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).First(&s).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// SessionFilter 是场次列表过滤条件。
type SessionFilter struct {
	MerchantID    string
	Status        *string
	From          *time.Time
	To            *time.Time
	PublishedOnly bool
}

// ListSessions 分页查询场次。
func (r *Repo) ListSessions(ctx context.Context, f SessionFilter, offset, limit int) ([]BusinessSession, int64, error) {
	q := r.conn(ctx).Model(&BusinessSession{}).Where("merchant_id = ?", f.MerchantID)
	if f.PublishedOnly {
		q = q.Where("status = ?", SessionStatusPublished)
	}
	if f.Status != nil {
		q = q.Where("status = ?", *f.Status)
	}
	if f.From != nil {
		q = q.Where("start_at >= ?", f.From.UTC())
	}
	if f.To != nil {
		q = q.Where("start_at <= ?", f.To.UTC())
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []BusinessSession
	if err := q.Order("start_at ASC, created_at ASC, id ASC").Offset(offset).Limit(limit).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// UpdateSession 更新场次。
func (r *Repo) UpdateSession(ctx context.Context, s *BusinessSession) error {
	return r.conn(ctx).Save(s).Error
}

// LatestPublishedSession 返回商户最近一个已发布/已结束场次（按 start_at 倒序；用于复制上一场）。
func (r *Repo) LatestPublishedSession(ctx context.Context, merchantID string) (*BusinessSession, error) {
	var s BusinessSession
	err := r.conn(ctx).
		Where("merchant_id = ? AND status IN ?", merchantID, []string{SessionStatusPublished, SessionStatusEnded}).
		Order("start_at DESC, created_at DESC, id DESC").
		First(&s).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// NextPublishedSession 返回商户在指定时间之后的最近一个已发布场次（不存在返回 nil, nil）。
func (r *Repo) NextPublishedSession(ctx context.Context, merchantID string, after time.Time) (*BusinessSession, error) {
	var s BusinessSession
	err := r.conn(ctx).
		Where("merchant_id = ? AND status = ? AND start_at >= ?", merchantID, SessionStatusPublished, after.UTC()).
		Order("start_at ASC, created_at ASC, id ASC").
		First(&s).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// PublishedSessionOnDay 返回商户在指定营业日的已发布场次（不存在返回 nil, nil）。
func (r *Repo) PublishedSessionOnDay(ctx context.Context, merchantID string, day time.Time) (*BusinessSession, error) {
	var s BusinessSession
	err := r.conn(ctx).
		Where("merchant_id = ? AND status = ? AND day = ?", merchantID, SessionStatusPublished, day.Format("2006-01-02")).
		Order("start_at ASC, id ASC").
		First(&s).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// ActiveSessionOverlapping 返回商户在给定时间区间内的活动场次（草稿/已发布）。
func (r *Repo) ActiveSessionOnDay(ctx context.Context, merchantID string, day time.Time) ([]BusinessSession, error) {
	var rows []BusinessSession
	err := r.conn(ctx).
		Where("merchant_id = ? AND day = ? AND status IN ?", merchantID, day.Format("2006-01-02"),
			[]string{SessionStatusDraft, SessionStatusPublished}).
		Order("start_at ASC, id ASC").
		Find(&rows).Error
	return rows, err
}

// ---- session_menu_item ----

// CreateSessionMenuItem 插入场次菜单项。
func (r *Repo) CreateSessionMenuItem(ctx context.Context, it *SessionMenuItem) error {
	return r.conn(ctx).Create(it).Error
}

// GetSessionMenuItemByID 按主键查询场次菜单项（不存在返回 nil, nil）。
func (r *Repo) GetSessionMenuItemByID(ctx context.Context, id string) (*SessionMenuItem, error) {
	var it SessionMenuItem
	err := r.conn(ctx).Where("id = ?", id).First(&it).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &it, nil
}

// ListSessionMenuItems 查询多个场次的菜单项（按场次、排序值、主键排序）。
func (r *Repo) ListSessionMenuItems(ctx context.Context, sessionIDs []string) ([]SessionMenuItem, error) {
	if len(sessionIDs) == 0 {
		return []SessionMenuItem{}, nil
	}
	var rows []SessionMenuItem
	err := r.conn(ctx).
		Where("session_id IN ?", sessionIDs).
		Order("session_id ASC, sort_order ASC, id ASC").
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// LockSessionMenuItem 以 FOR UPDATE 锁定单个菜单项（不存在返回 nil, nil）。
func (r *Repo) LockSessionMenuItem(ctx context.Context, id string) (*SessionMenuItem, error) {
	var it SessionMenuItem
	err := r.conn(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).First(&it).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &it, nil
}

// LockSessionMenuItemsByIDs 按主键升序以 FOR UPDATE 锁定多个菜单项（避免死锁）。
func (r *Repo) LockSessionMenuItemsByIDs(ctx context.Context, ids []string) ([]SessionMenuItem, error) {
	if len(ids) == 0 {
		return []SessionMenuItem{}, nil
	}
	var rows []SessionMenuItem
	err := r.conn(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id IN ?", ids).
		Order("id ASC").
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// LockSessionMenuItemsBySession 按主键升序以 FOR UPDATE 锁定场次下全部菜单项。
func (r *Repo) LockSessionMenuItemsBySession(ctx context.Context, sessionID string) ([]SessionMenuItem, error) {
	var rows []SessionMenuItem
	err := r.conn(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("session_id = ?", sessionID).
		Order("id ASC").
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// UpdateSessionMenuItem 更新场次菜单项。
func (r *Repo) UpdateSessionMenuItem(ctx context.Context, it *SessionMenuItem) error {
	return r.conn(ctx).Save(it).Error
}

// DeleteSessionMenuItem 删除场次菜单项。
func (r *Repo) DeleteSessionMenuItem(ctx context.Context, id string) error {
	return r.conn(ctx).Where("id = ?", id).Delete(&SessionMenuItem{}).Error
}

// ---- time_slot ----

// CreateTimeSlot 插入时段。
func (r *Repo) CreateTimeSlot(ctx context.Context, t *TimeSlot) error {
	return r.conn(ctx).Create(t).Error
}

// GetTimeSlotByID 按主键查询时段（不存在返回 nil, nil）。
func (r *Repo) GetTimeSlotByID(ctx context.Context, id string) (*TimeSlot, error) {
	var t TimeSlot
	err := r.conn(ctx).Where("id = ?", id).First(&t).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// ListTimeSlots 查询商户时段（sessionID 可选）。
func (r *Repo) ListTimeSlots(ctx context.Context, merchantID string, sessionID *string) ([]TimeSlot, error) {
	q := r.conn(ctx).Where("merchant_id = ?", merchantID)
	if sessionID != nil {
		q = q.Where("session_id = ?", *sessionID)
	}
	var rows []TimeSlot
	err := q.Order("session_id ASC, start_time ASC, id ASC").Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// ListTimeSlotsBySession 查询单个场次的时段（按开始时间排序）。
func (r *Repo) ListTimeSlotsBySession(ctx context.Context, sessionID string) ([]TimeSlot, error) {
	var rows []TimeSlot
	err := r.conn(ctx).Where("session_id = ?", sessionID).
		Order("start_time ASC, id ASC").Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// LockTimeSlot 以 FOR UPDATE 锁定单个时段（不存在返回 nil, nil）。
func (r *Repo) LockTimeSlot(ctx context.Context, id string) (*TimeSlot, error) {
	var t TimeSlot
	err := r.conn(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).First(&t).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// LockTimeSlotsByIDs 按主键升序以 FOR UPDATE 锁定多个时段。
func (r *Repo) LockTimeSlotsByIDs(ctx context.Context, ids []string) ([]TimeSlot, error) {
	if len(ids) == 0 {
		return []TimeSlot{}, nil
	}
	var rows []TimeSlot
	err := r.conn(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id IN ?", ids).
		Order("id ASC").
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// LockTimeSlotsBySession 按主键升序以 FOR UPDATE 锁定场次下全部时段。
func (r *Repo) LockTimeSlotsBySession(ctx context.Context, sessionID string) ([]TimeSlot, error) {
	var rows []TimeSlot
	err := r.conn(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("session_id = ?", sessionID).
		Order("id ASC").
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// UpdateTimeSlot 更新时段。
func (r *Repo) UpdateTimeSlot(ctx context.Context, t *TimeSlot) error {
	return r.conn(ctx).Save(t).Error
}

// ---- merchant / city 投影 ----

// GetMerchantRow 查询商户投影（不存在返回 nil, nil）。
func (r *Repo) GetMerchantRow(ctx context.Context, id string) (*MerchantRow, error) {
	var m MerchantRow
	err := r.conn(ctx).Raw(
		"SELECT id, platform_id, city_id, name, category, description, address, lat, lng, status FROM merchant WHERE id = ?",
		id,
	).Scan(&m).Error
	if err != nil {
		return nil, err
	}
	if m.ID == "" {
		return nil, nil
	}
	return &m, nil
}

// GetCityRow 查询城市投影（不存在返回 nil, nil）。
func (r *Repo) GetCityRow(ctx context.Context, id string) (*CityRow, error) {
	var c CityRow
	err := r.conn(ctx).Raw(
		"SELECT id, timezone, business_day_cutoff_hours FROM city WHERE id = ?",
		id,
	).Scan(&c).Error
	if err != nil {
		return nil, err
	}
	if c.ID == "" {
		return nil, nil
	}
	return &c, nil
}

// ---- T10/T11 表守卫读写（booking/booking_item/payment/refund/outbox_task/event_log） ----

// OrderSummary 是场次订单汇总。
type OrderSummary struct {
	PaidCount     int
	RedeemedCount int
	RevenueFen    int
}

// SessionOrdersSummary 汇总场次有效订单（paid/confirmed/redeemed）的数量与金额（缺表返回零值）。
func (r *Repo) SessionOrdersSummary(ctx context.Context, sessionID string) (OrderSummary, error) {
	var out OrderSummary
	ok, err := r.tableExists(ctx, "booking")
	if err != nil || !ok {
		return out, err
	}
	err = r.conn(ctx).Raw(
		"SELECT COUNT(*) AS paid_count, COALESCE(SUM(CASE WHEN status = 'redeemed' THEN 1 ELSE 0 END),0) AS redeemed_count, "+
			"COALESCE(SUM(CASE WHEN status IN ('paid','confirmed','redeemed') THEN total_amount_fen ELSE 0 END),0) AS revenue_fen "+
			"FROM booking WHERE session_id = ? AND status IN ('paid','confirmed','redeemed')",
		sessionID,
	).Scan(&out).Error
	return out, err
}

// ItemSoldRow 是单个场次菜单项的有效订单汇总。
type ItemSoldRow struct {
	SessionMenuItemID string
	SoldQty           int
}

// SessionItemSoldQty 按 session_menu_item_id 汇总有效订单（paid/confirmed/redeemed）已售数量（缺表返回空）。
func (r *Repo) SessionItemSoldQty(ctx context.Context, sessionID string) (map[string]int, error) {
	out := map[string]int{}
	ok, err := r.tableExists(ctx, "booking_item")
	if err != nil || !ok {
		return out, err
	}
	ok, err = r.tableExists(ctx, "booking")
	if err != nil || !ok {
		return out, err
	}
	var rows []ItemSoldRow
	err = r.conn(ctx).Raw(
		"SELECT bi.session_menu_item_id AS session_menu_item_id, COALESCE(SUM(bi.qty),0) AS sold_qty "+
			"FROM booking_item bi JOIN booking b ON b.id = bi.booking_id "+
			"WHERE b.session_id = ? AND b.status IN ('paid','confirmed','redeemed') "+
			"GROUP BY bi.session_menu_item_id",
		sessionID,
	).Scan(&rows).Error
	if err != nil {
		return out, err
	}
	for _, row := range rows {
		out[row.SessionMenuItemID] = row.SoldQty
	}
	return out, nil
}

// SlotBookingRow 是单个时段的有效订单汇总。
type SlotBookingRow struct {
	SlotID       string
	BookingCount int
	PartyCount   int
}

// SessionSlotSummary 按 slot_id 汇总有效订单的订单数与人数（缺表返回空）。
func (r *Repo) SessionSlotSummary(ctx context.Context, sessionID string) (map[string]SlotBookingRow, error) {
	out := map[string]SlotBookingRow{}
	ok, err := r.tableExists(ctx, "booking")
	if err != nil || !ok {
		return out, err
	}
	var rows []SlotBookingRow
	err = r.conn(ctx).Raw(
		"SELECT slot_id AS slot_id, COUNT(*) AS booking_count, COALESCE(SUM(party_size),0) AS party_count "+
			"FROM booking WHERE session_id = ? AND slot_id IS NOT NULL AND status IN ('paid','confirmed','redeemed') "+
			"GROUP BY slot_id",
		sessionID,
	).Scan(&rows).Error
	if err != nil {
		return out, err
	}
	for _, row := range rows {
		out[row.SlotID] = row
	}
	return out, nil
}

// BookingRow 是 T09 读写 booking 所需的投影（T10 完整模型就绪前使用）。
type BookingRow struct {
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
	PayableAmountFen        int
	RuleSnapshotJSON        []byte
	LocationSnapshotJSON    []byte
	PendingChangeNoticeJSON []byte
	SessionStartAtSnapshot  *time.Time
	PartySize               int
	ContactName             *string
	ContactPhone            *string
	Remark                  *string
	ExpiresAt               *time.Time
	PaidAt                  *time.Time
	ConfirmedAt             *time.Time
	CancelledAt             *time.Time
	RefundedAt              *time.Time
	RedeemedAt              *time.Time
	RefundedAmountFen       int
	CreatedAt               time.Time
	UpdatedAt               time.Time
}

// GetBookingByID 查询订单（缺表或不存在返回 nil, nil）。
func (r *Repo) GetBookingByID(ctx context.Context, id string) (*BookingRow, error) {
	ok, err := r.tableExists(ctx, "booking")
	if err != nil || !ok {
		return nil, err
	}
	var row BookingRow
	res := r.conn(ctx).Raw(
		"SELECT id, booking_no, merchant_id, city_id, user_id, session_id, slot_id, status, "+
			"deposit_fen, total_amount_fen, "+
			"COALESCE(total_amount_fen - deposit_fen, 0) AS payable_amount_fen, "+
			"rule_snapshot_json, location_snapshot_json, pending_change_notice_json, session_start_at_snapshot, "+
			"party_size, contact_name, contact_phone_masked AS contact_phone, remark, expires_at, paid_at, confirmed_at, "+
			"cancelled_at, redeemed_at, 0 AS refunded_amount_fen, created_at, updated_at "+
			"FROM booking WHERE id = ?",
		id,
	).Scan(&row)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 || row.ID == "" {
		return nil, nil
	}
	return &row, nil
}

// ListActiveBookingsForSession 查询场次未完成订单（排除已核销/已取消/已过期/已退款/爽约）。
func (r *Repo) ListActiveBookingsForSession(ctx context.Context, sessionID string) ([]BookingRow, error) {
	ok, err := r.tableExists(ctx, "booking")
	if err != nil || !ok {
		return []BookingRow{}, err
	}
	var rows []BookingRow
	err = r.conn(ctx).Raw(
		"SELECT id, booking_no, merchant_id, city_id, user_id, session_id, slot_id, status, "+
			"deposit_fen, total_amount_fen, "+
			"COALESCE(total_amount_fen - deposit_fen, 0) AS payable_amount_fen, "+
			"rule_snapshot_json, location_snapshot_json, pending_change_notice_json, session_start_at_snapshot, "+
			"party_size, contact_name, contact_phone_masked AS contact_phone, remark, expires_at, paid_at, confirmed_at, "+
			"cancelled_at, redeemed_at, 0 AS refunded_amount_fen, created_at, updated_at "+
			"FROM booking WHERE session_id = ? AND status NOT IN ('redeemed','cancelled','expired','refunded','closed_no_show') "+
			"ORDER BY id ASC",
		sessionID,
	).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// BookingItemRow 是 booking_item 投影。
type BookingItemRow struct {
	ID                string
	BookingID         string
	SessionMenuItemID string
	DishID            string
	DishNameSnapshot  string
	Qty               int
	UnitPriceFen      int
	AmountFen         int
}

// ListBookingItems 查询订单明细（缺表返回空）。
func (r *Repo) ListBookingItems(ctx context.Context, bookingID string) ([]BookingItemRow, error) {
	ok, err := r.tableExists(ctx, "booking_item")
	if err != nil || !ok {
		return []BookingItemRow{}, err
	}
	var rows []BookingItemRow
	err = r.conn(ctx).Raw(
		"SELECT id, booking_id, session_menu_item_id, dish_id, dish_name_snapshot, qty, unit_price_fen, amount_fen "+
			"FROM booking_item WHERE booking_id = ? ORDER BY id ASC",
		bookingID,
	).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// ListBookingItemsForRelease 按 session_menu_item_id 主键升序返回订单明细（保证与下单一致的加锁顺序）。
func (r *Repo) ListBookingItemsForRelease(ctx context.Context, bookingID string) ([]BookingItemRow, error) {
	ok, err := r.tableExists(ctx, "booking_item")
	if err != nil || !ok {
		return []BookingItemRow{}, err
	}
	var rows []BookingItemRow
	err = r.conn(ctx).Raw(
		"SELECT id, booking_id, session_menu_item_id, dish_id, dish_name_snapshot, qty, unit_price_fen, amount_fen "+
			"FROM booking_item WHERE booking_id = ? ORDER BY session_menu_item_id ASC, id ASC",
		bookingID,
	).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// MarkBookingInventoryReleased 原子标记订单库存已释放；返回本次是否由调用方首次标记。
func (r *Repo) MarkBookingInventoryReleased(ctx context.Context, bookingID string, now time.Time) (bool, error) {
	ok, err := r.tableExists(ctx, "booking")
	if err != nil || !ok {
		return false, err
	}
	res := r.conn(ctx).Exec(
		"UPDATE booking SET inventory_released_at = ?, updated_at = ? WHERE id = ? AND inventory_released_at IS NULL",
		now, now, bookingID,
	)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

// GetBookingSlotID 查询订单绑定的时段 ID（未绑定或订单不存在返回 nil）。
func (r *Repo) GetBookingSlotID(ctx context.Context, bookingID string) (*string, error) {
	ok, err := r.tableExists(ctx, "booking")
	if err != nil || !ok {
		return nil, err
	}
	var row struct {
		SlotID *string `gorm:"column:slot_id"`
	}
	res := r.conn(ctx).Raw("SELECT slot_id FROM booking WHERE id = ?", bookingID).Scan(&row)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, nil
	}
	return row.SlotID, nil
}

// PaymentRow 是 payment 投影。
type PaymentRow struct {
	ID         string
	BookingID  string
	MerchantID string
	Provider   string
	AmountFen  int
	Status     string
	PaidAt     *time.Time
}

// GetLatestPayment 查询订单最新支付记录（缺表或不存在返回 nil, nil）。
func (r *Repo) GetLatestPayment(ctx context.Context, bookingID string) (*PaymentRow, error) {
	ok, err := r.tableExists(ctx, "payment")
	if err != nil || !ok {
		return nil, err
	}
	var row PaymentRow
	res := r.conn(ctx).Raw(
		"SELECT id, booking_id, merchant_id, provider, amount_fen, status, paid_at "+
			"FROM payment WHERE booking_id = ? ORDER BY created_at DESC, id DESC LIMIT 1",
		bookingID,
	).Scan(&row)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 || row.ID == "" {
		return nil, nil
	}
	return &row, nil
}

// RefundRow 是 refund 投影。
type RefundRow struct {
	ID             string
	PaymentID      string
	BookingID      string
	MerchantID     string
	Provider       string
	ExternalRef    *string
	RefundNo       string
	AmountFen      int
	Reason         *string
	Status         string
	RequestedBy    string
	ApprovedBy     *string
	IdempotencyKey string
	RequestedAt    *time.Time
	CompletedAt    *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// GetRefundByBookingAndKey 按 (booking_id, idempotency_key) 查询退款（缺表或不存在返回 nil, nil）。
func (r *Repo) GetRefundByBookingAndKey(ctx context.Context, bookingID, key string) (*RefundRow, error) {
	ok, err := r.tableExists(ctx, "refund")
	if err != nil || !ok {
		return nil, err
	}
	var row RefundRow
	res := r.conn(ctx).Raw(
		"SELECT id, payment_id, booking_id, merchant_id, provider, external_ref, refund_no, amount_fen, reason, status, "+
			"requested_by, approved_by, idempotency_key, requested_at, completed_at, created_at, updated_at "+
			"FROM refund WHERE booking_id = ? AND idempotency_key = ? LIMIT 1",
		bookingID, key,
	).Scan(&row)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 || row.ID == "" {
		return nil, nil
	}
	return &row, nil
}

// SumActiveRefundFen 汇总订单已申请/已完成（非 failed/cancelled）的退款金额（缺表返回 0）。
func (r *Repo) SumActiveRefundFen(ctx context.Context, bookingID string) (int, error) {
	ok, err := r.tableExists(ctx, "refund")
	if err != nil || !ok {
		return 0, err
	}
	var sum int
	err = r.conn(ctx).Raw(
		"SELECT COALESCE(SUM(amount_fen),0) FROM refund WHERE booking_id = ? AND status NOT IN ('failed','cancelled')",
		bookingID,
	).Scan(&sum).Error
	return sum, err
}

// CreateRefund 插入退款记录。
func (r *Repo) CreateRefund(ctx context.Context, row *RefundRow) error {
	return r.conn(ctx).Exec(
		"INSERT INTO refund (id, payment_id, booking_id, merchant_id, provider, external_ref, refund_no, amount_fen, reason, status, "+
			"requested_by, approved_by, idempotency_key, requested_at, completed_at, created_at, updated_at) "+
			"VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		row.ID, row.PaymentID, row.BookingID, row.MerchantID, row.Provider, row.ExternalRef, row.RefundNo, row.AmountFen,
		row.Reason, row.Status, row.RequestedBy, row.ApprovedBy, row.IdempotencyKey, row.RequestedAt, row.CompletedAt,
		row.CreatedAt, row.UpdatedAt,
	).Error
}

// UpdateBookingStatus 更新订单状态及可选字段（缺表安全跳过）。
func (r *Repo) UpdateBookingStatus(ctx context.Context, bookingID, status string, now time.Time, extra map[string]any) error {
	ok, err := r.tableExists(ctx, "booking")
	if err != nil || !ok {
		return err
	}
	updates := map[string]any{"status": status, "updated_at": now}
	for k, v := range extra {
		updates[k] = v
	}
	return r.conn(ctx).Table("booking").Where("id = ?", bookingID).Updates(updates).Error
}

// SetBookingPendingChangeNotice 写入订单待确认变更通知 JSON（缺表安全跳过）。
func (r *Repo) SetBookingPendingChangeNotice(ctx context.Context, bookingID string, notice []byte, now time.Time) error {
	ok, err := r.tableExists(ctx, "booking")
	if err != nil || !ok {
		return err
	}
	return r.conn(ctx).Exec(
		"UPDATE booking SET pending_change_notice_json = ?, updated_at = ? WHERE id = ?",
		string(notice), now, bookingID,
	).Error
}

// ClearBookingPendingChangeNotice 清空订单待确认变更通知（缺表安全跳过）。
func (r *Repo) ClearBookingPendingChangeNotice(ctx context.Context, bookingID string, now time.Time) error {
	ok, err := r.tableExists(ctx, "booking")
	if err != nil || !ok {
		return err
	}
	return r.conn(ctx).Exec(
		"UPDATE booking SET pending_change_notice_json = NULL, updated_at = ? WHERE id = ?",
		now, bookingID,
	).Error
}

// EnqueueOutbox 写入 outbox_task（缺表安全跳过；幂等键冲突忽略）。
func (r *Repo) EnqueueOutbox(ctx context.Context, id, taskType, aggregateType, aggregateID, payloadJSON, idempotencyKey string, now time.Time) error {
	ok, err := r.tableExists(ctx, "outbox_task")
	if err != nil || !ok {
		return err
	}
	return r.conn(ctx).Exec(
		"INSERT IGNORE INTO outbox_task (id, task_type, aggregate_type, aggregate_id, payload_json, idempotency_key, status, "+
			"attempts, max_attempts, next_run_at, created_at, updated_at) "+
			"VALUES (?, ?, ?, ?, ?, ?, 'pending', 0, 5, ?, ?, ?)",
		id, taskType, aggregateType, aggregateID, payloadJSON, idempotencyKey, now, now, now,
	).Error
}

// AppendEventLog 写入 event_log（缺表安全跳过；dedup_key 冲突忽略）。
func (r *Repo) AppendEventLog(ctx context.Context, id, platformID, cityID, merchantID, userRef, eventType, propertiesJSON, dedupKey string, occurredAt time.Time) error {
	ok, err := r.tableExists(ctx, "event_log")
	if err != nil || !ok {
		return err
	}
	return r.conn(ctx).Exec(
		"INSERT IGNORE INTO event_log (id, platform_id, city_id, merchant_id, session_id, user_ref, source, event_type, "+
			"properties_json, occurred_at, dedup_key) VALUES (?, ?, ?, ?, NULL, ?, 'system', ?, ?, ?, ?)",
		id, platformID, cityID, merchantID, userRef, eventType, propertiesJSON, occurredAt, dedupKey,
	).Error
}
