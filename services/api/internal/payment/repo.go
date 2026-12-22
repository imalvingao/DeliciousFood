package payment

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
	"github.com/imalvingao/DeliciousFood/services/api/internal/trade"
)

// Repo 封装 T10 表的数据库访问；事务内调用时自动复用 ctx 中的事务连接。
type Repo struct {
	db *gorm.DB
}

// NewRepo 构造仓储。
func NewRepo(gdb *gorm.DB) *Repo {
	return &Repo{db: gdb}
}

func (r *Repo) conn(ctx context.Context) *gorm.DB {
	return db.Conn(ctx, r.db)
}

// ---- booking ----

// GetBookingByID 按主键查询订单（不存在返回 nil, nil）。
func (r *Repo) GetBookingByID(ctx context.Context, id string) (*Booking, error) {
	var b Booking
	err := r.conn(ctx).Where("id = ?", id).First(&b).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &b, nil
}

// LockBookingByID 以 FOR UPDATE 锁定订单行（不存在返回 nil, nil）。
func (r *Repo) LockBookingByID(ctx context.Context, id string) (*Booking, error) {
	var b Booking
	err := r.conn(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).First(&b).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &b, nil
}

// GetBookingByBookingNo 按订单号查询订单（不存在返回 nil, nil）。
func (r *Repo) GetBookingByBookingNo(ctx context.Context, bookingNo string) (*Booking, error) {
	var b Booking
	err := r.conn(ctx).Where("booking_no = ?", bookingNo).First(&b).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &b, nil
}

// GetBookingByMerchantAndKey 按 (merchant_id, idempotency_key) 查询订单（不存在返回 nil, nil）。
func (r *Repo) GetBookingByMerchantAndKey(ctx context.Context, merchantID, key string) (*Booking, error) {
	var b Booking
	err := r.conn(ctx).Where("merchant_id = ? AND idempotency_key = ?", merchantID, key).First(&b).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &b, nil
}

// CreateBooking 插入订单。
func (r *Repo) CreateBooking(ctx context.Context, b *Booking) error {
	return r.conn(ctx).Create(b).Error
}

// UpdateBookingFields 更新订单指定字段。
func (r *Repo) UpdateBookingFields(ctx context.Context, id string, updates map[string]any) error {
	return r.conn(ctx).Table("booking").Where("id = ?", id).Updates(updates).Error
}

// BookingFilter 是订单列表过滤条件。
type BookingFilter struct {
	UserID     *string
	MerchantID *string
	SessionID  *string
	SlotID     *string
	Status     *string
	From       *time.Time
	To         *time.Time
}

// ListBookings 分页查询订单。
func (r *Repo) ListBookings(ctx context.Context, f BookingFilter, offset, limit int) ([]Booking, int64, error) {
	q := r.conn(ctx).Model(&Booking{})
	if f.UserID != nil && *f.UserID != "" {
		q = q.Where("user_id = ?", *f.UserID)
	}
	if f.MerchantID != nil && *f.MerchantID != "" {
		q = q.Where("merchant_id = ?", *f.MerchantID)
	}
	if f.SessionID != nil && *f.SessionID != "" {
		q = q.Where("session_id = ?", *f.SessionID)
	}
	if f.SlotID != nil && *f.SlotID != "" {
		q = q.Where("slot_id = ?", *f.SlotID)
	}
	if f.Status != nil && *f.Status != "" {
		q = q.Where("status = ?", *f.Status)
	}
	if f.From != nil {
		q = q.Where("created_at >= ?", f.From.UTC())
	}
	if f.To != nil {
		q = q.Where("created_at <= ?", f.To.UTC())
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []Booking
	if err := q.Order("created_at DESC, id DESC").Offset(offset).Limit(limit).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// CreateBookingItem 插入订单明细。
func (r *Repo) CreateBookingItem(ctx context.Context, it *BookingItem) error {
	return r.conn(ctx).Create(it).Error
}

// ListBookingItems 查询订单明细（按 session_menu_item_id 升序，便于释放库存时保持主键顺序）。
func (r *Repo) ListBookingItems(ctx context.Context, bookingID string) ([]BookingItem, error) {
	var rows []BookingItem
	err := r.conn(ctx).Where("booking_id = ?", bookingID).
		Order("session_menu_item_id ASC, id ASC").Find(&rows).Error
	return rows, err
}

// ---- payment ----

// GetPaymentByID 按主键查询支付单（不存在返回 nil, nil）。
func (r *Repo) GetPaymentByID(ctx context.Context, id string) (*Payment, error) {
	var p Payment
	err := r.conn(ctx).Where("id = ?", id).First(&p).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// LockPaymentByID 以 FOR UPDATE 锁定支付单（不存在返回 nil, nil）。
func (r *Repo) LockPaymentByID(ctx context.Context, id string) (*Payment, error) {
	var p Payment
	err := r.conn(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).First(&p).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// GetPaymentByProviderExternalRef 按 (provider, external_ref) 查询支付单（不存在返回 nil, nil）。
func (r *Repo) GetPaymentByProviderExternalRef(ctx context.Context, provider, externalRef string) (*Payment, error) {
	var p Payment
	err := r.conn(ctx).Where("provider = ? AND external_ref = ?", provider, externalRef).First(&p).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// GetLatestPaymentByBooking 查询订单最新支付单（不存在返回 nil, nil）。
func (r *Repo) GetLatestPaymentByBooking(ctx context.Context, bookingID string) (*Payment, error) {
	var p Payment
	err := r.conn(ctx).Where("booking_id = ?", bookingID).Order("created_at DESC, id DESC").First(&p).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// ListPaymentsByBooking 查询订单全部支付单。
func (r *Repo) ListPaymentsByBooking(ctx context.Context, bookingID string) ([]Payment, error) {
	var rows []Payment
	err := r.conn(ctx).Where("booking_id = ?", bookingID).Order("created_at ASC, id ASC").Find(&rows).Error
	return rows, err
}

// CreatePayment 插入支付单。
func (r *Repo) CreatePayment(ctx context.Context, p *Payment) error {
	return r.conn(ctx).Create(p).Error
}

// UpdatePaymentFields 更新支付单指定字段。
func (r *Repo) UpdatePaymentFields(ctx context.Context, id string, updates map[string]any) error {
	return r.conn(ctx).Table("payment").Where("id = ?", id).Updates(updates).Error
}

// ---- refund ----

// GetRefundByID 按主键查询退款单（不存在返回 nil, nil）。
func (r *Repo) GetRefundByID(ctx context.Context, id string) (*Refund, error) {
	var rf Refund
	err := r.conn(ctx).Where("id = ?", id).First(&rf).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rf, nil
}

// LockRefundByID 以 FOR UPDATE 锁定退款单（不存在返回 nil, nil）。
func (r *Repo) LockRefundByID(ctx context.Context, id string) (*Refund, error) {
	var rf Refund
	err := r.conn(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).First(&rf).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rf, nil
}

// ListRefundsByBooking 查询订单退款记录。
func (r *Repo) ListRefundsByBooking(ctx context.Context, bookingID string) ([]Refund, error) {
	var rows []Refund
	err := r.conn(ctx).Where("booking_id = ?", bookingID).Order("created_at ASC, id ASC").Find(&rows).Error
	return rows, err
}

// GetRefundByMerchantAndKey 按 (merchant_id, idempotency_key) 查询退款单（不存在返回 nil, nil）。
func (r *Repo) GetRefundByMerchantAndKey(ctx context.Context, merchantID, key string) (*Refund, error) {
	var rf Refund
	err := r.conn(ctx).Where("merchant_id = ? AND idempotency_key = ?", merchantID, key).First(&rf).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rf, nil
}

// GetRefundByProviderExternalRef 按 (provider, external_ref) 查询退款单。
func (r *Repo) GetRefundByProviderExternalRef(ctx context.Context, provider, externalRef string) (*Refund, error) {
	var rf Refund
	err := r.conn(ctx).Where("provider = ? AND external_ref = ?", provider, externalRef).First(&rf).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rf, nil
}

// GetRefundByRefundNo 按退款单号查询退款单。
func (r *Repo) GetRefundByRefundNo(ctx context.Context, refundNo string) (*Refund, error) {
	var rf Refund
	err := r.conn(ctx).Where("refund_no = ?", refundNo).First(&rf).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rf, nil
}

// CreateRefund 插入退款单。
func (r *Repo) CreateRefund(ctx context.Context, rf *Refund) error {
	return r.conn(ctx).Create(rf).Error
}

// UpdateRefundFields 更新退款单指定字段。
func (r *Repo) UpdateRefundFields(ctx context.Context, id string, updates map[string]any) error {
	return r.conn(ctx).Table("refund").Where("id = ?", id).Updates(updates).Error
}

// SumSuccessRefundFen 汇总订单已成功退款金额。
func (r *Repo) SumSuccessRefundFen(ctx context.Context, bookingID string) (int, error) {
	var sum int
	err := r.conn(ctx).Raw(
		"SELECT COALESCE(SUM(amount_fen),0) FROM refund WHERE booking_id = ? AND status = ?",
		bookingID, RefundStatusSuccess,
	).Scan(&sum).Error
	return sum, err
}

// SumActiveRefundFen 汇总订单处理中/已成功（非 failed/cancelled）的退款金额。
func (r *Repo) SumActiveRefundFen(ctx context.Context, bookingID string) (int, error) {
	var sum int
	err := r.conn(ctx).Raw(
		"SELECT COALESCE(SUM(amount_fen),0) FROM refund WHERE booking_id = ? AND status NOT IN (?, ?)",
		bookingID, RefundStatusFailed, RefundStatusCancelled,
	).Scan(&sum).Error
	return sum, err
}

// ---- redemption ----

// GetRedemptionByBooking 按订单查询核销记录（不存在返回 nil, nil）。
func (r *Repo) GetRedemptionByBooking(ctx context.Context, bookingID string) (*Redemption, error) {
	var rd Redemption
	err := r.conn(ctx).Where("booking_id = ?", bookingID).First(&rd).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rd, nil
}

// CreateRedemption 插入核销记录（booking_id 唯一约束保证单次成功）。
func (r *Repo) CreateRedemption(ctx context.Context, rd *Redemption) error {
	return r.conn(ctx).Create(rd).Error
}

// ---- reconcile_case ----

// CreateReconcileCase 插入对账异常工单；UNIQUE(type,provider,external_ref) 冲突时幂等忽略。
func (r *Repo) CreateReconcileCase(ctx context.Context, rc *ReconcileCase) error {
	return r.conn(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(rc).Error
}

// GetReconcileCaseByID 按主键查询对账工单（不存在返回 nil, nil）。
func (r *Repo) GetReconcileCaseByID(ctx context.Context, id string) (*ReconcileCase, error) {
	var rc ReconcileCase
	err := r.conn(ctx).Where("id = ?", id).First(&rc).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rc, nil
}

// LockReconcileCaseByID 以 FOR UPDATE 锁定对账工单（不存在返回 nil, nil）。
func (r *Repo) LockReconcileCaseByID(ctx context.Context, id string) (*ReconcileCase, error) {
	var rc ReconcileCase
	err := r.conn(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).First(&rc).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rc, nil
}

// ListReconcileCases 分页查询对账工单。
func (r *Repo) ListReconcileCases(ctx context.Context, status *string, offset, limit int) ([]ReconcileCase, int64, error) {
	q := r.conn(ctx).Model(&ReconcileCase{})
	if status != nil && *status != "" {
		q = q.Where("status = ?", *status)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []ReconcileCase
	if err := q.Order("created_at DESC, id DESC").Offset(offset).Limit(limit).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// UpdateReconcileCaseFields 更新对账工单指定字段。
func (r *Repo) UpdateReconcileCaseFields(ctx context.Context, id string, updates map[string]any) error {
	return r.conn(ctx).Table("reconcile_case").Where("id = ?", id).Updates(updates).Error
}

// ---- outbox_task ----

// EnqueueOutbox 写入 outbox_task（idempotency_key 冲突时幂等忽略）。
func (r *Repo) EnqueueOutbox(ctx context.Context, t *OutboxTask) error {
	if t.MaxAttempts <= 0 {
		t.MaxAttempts = 5
	}
	if t.Status == "" {
		t.Status = OutboxStatusPending
	}
	return r.conn(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(t).Error
}

// GetOutboxTaskByID 按主键查询 outbox 任务。
func (r *Repo) GetOutboxTaskByID(ctx context.Context, id string) (*OutboxTask, error) {
	var t OutboxTask
	err := r.conn(ctx).Where("id = ?", id).First(&t).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// ListOutboxTasks 分页查询 outbox 任务。
func (r *Repo) ListOutboxTasks(ctx context.Context, status *string, offset, limit int) ([]OutboxTask, int64, error) {
	q := r.conn(ctx).Model(&OutboxTask{})
	if status != nil && *status != "" {
		q = q.Where("status = ?", *status)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []OutboxTask
	if err := q.Order("created_at DESC, id DESC").Offset(offset).Limit(limit).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// ClaimDueOutboxTasks 以 FOR UPDATE SKIP LOCKED 认领到期的 pending 任务并置为 running。
// 必须在事务内调用（ctx 携带事务）。
func (r *Repo) ClaimDueOutboxTasks(ctx context.Context, now time.Time, workerID string, limit int) ([]OutboxTask, error) {
	if limit <= 0 {
		limit = 20
	}
	var rows []OutboxTask
	if err := r.conn(ctx).Raw(
		"SELECT * FROM outbox_task WHERE status = ? AND (next_run_at IS NULL OR next_run_at <= ?) "+
			"ORDER BY COALESCE(next_run_at, created_at) ASC, id ASC LIMIT ? FOR UPDATE SKIP LOCKED",
		OutboxStatusPending, now.UTC(), limit,
	).Scan(&rows).Error; err != nil {
		return nil, err
	}
	for i := range rows {
		if err := r.conn(ctx).Table("outbox_task").Where("id = ?", rows[i].ID).Updates(map[string]any{
			"status":     OutboxStatusRunning,
			"locked_by":  workerID,
			"locked_at":  now.UTC(),
			"updated_at": now.UTC(),
		}).Error; err != nil {
			return nil, err
		}
		rows[i].Status = OutboxStatusRunning
		rows[i].LockedBy = &workerID
		rows[i].LockedAt = &now
	}
	return rows, nil
}

// UpdateOutboxTaskFields 更新 outbox 任务指定字段。
func (r *Repo) UpdateOutboxTaskFields(ctx context.Context, id string, updates map[string]any) error {
	return r.conn(ctx).Table("outbox_task").Where("id = ?", id).Updates(updates).Error
}

// RequeueStaleRunningOutbox 将锁超时的 running 任务重新置为 pending（进程崩溃恢复）。
func (r *Repo) RequeueStaleRunningOutbox(ctx context.Context, staleBefore, now time.Time) error {
	return r.conn(ctx).Table("outbox_task").
		Where("status = ? AND locked_at IS NOT NULL AND locked_at < ?", OutboxStatusRunning, staleBefore.UTC()).
		Updates(map[string]any{
			"status":      OutboxStatusPending,
			"locked_by":   nil,
			"locked_at":   nil,
			"next_run_at": now.UTC(),
			"updated_at":  now.UTC(),
		}).Error
}

// ---- idempotency_record ----

// GetIdempotencyRecord 查询持久化幂等记录（不存在返回 nil, nil）。
func (r *Repo) GetIdempotencyRecord(ctx context.Context, scope, key string) (*IdempotencyRecord, error) {
	var rec IdempotencyRecord
	err := r.conn(ctx).Where("scope = ? AND idempotency_key = ?", scope, key).First(&rec).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

// InsertIdempotencyRecord 写入持久化幂等记录（冲突忽略）。
func (r *Repo) InsertIdempotencyRecord(ctx context.Context, rec *IdempotencyRecord) error {
	return r.conn(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(rec).Error
}

// IdempotencyRecord 是 idempotency_record 表映射。
type IdempotencyRecord struct {
	ID               string     `gorm:"column:id;primaryKey"`
	Scope            string     `gorm:"column:scope"`
	IdempotencyKey   string     `gorm:"column:idempotency_key"`
	RequestHash      string     `gorm:"column:request_hash"`
	ResponseStatus   *int       `gorm:"column:response_status"`
	ResponseBodyJSON *string    `gorm:"column:response_body_json"`
	ExpiresAt        *time.Time `gorm:"column:expires_at"`
	CreatedAt        time.Time  `gorm:"column:created_at"`
	UpdatedAt        time.Time  `gorm:"column:updated_at"`
}

// TableName 返回数据库表名。
func (IdempotencyRecord) TableName() string { return "idempotency_record" }

// ListPendingExpiredBookingIDs 查询已到支付截止时间仍为 pending_payment 的订单 ID（按 expires_at 升序）。
func (r *Repo) ListPendingExpiredBookingIDs(ctx context.Context, now time.Time, limit int) ([]string, error) {
	if limit <= 0 {
		limit = 100
	}
	var rows []struct {
		ID string `gorm:"column:id"`
	}
	if err := r.conn(ctx).Raw(
		"SELECT id FROM booking WHERE status = ? AND expires_at IS NOT NULL AND expires_at <= ? ORDER BY expires_at ASC, id ASC LIMIT ?",
		BookingStatusPendingPayment, now.UTC(), limit,
	).Scan(&rows).Error; err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	return ids, nil
}

// MarkNoShows 将已结束场次仍未核销的有效订单标记为 closed_no_show（爽约，订金不退）。
func (r *Repo) MarkNoShows(ctx context.Context, now time.Time) (int64, error) {
	res := r.conn(ctx).Exec(
		"UPDATE booking b JOIN business_session s ON s.id = b.session_id "+
			"SET b.status = ?, b.updated_at = ?, b.refund_from_status = NULL "+
			"WHERE b.status IN (?, ?) AND s.status IN (?, ?) AND s.end_at <= ?",
		BookingStatusClosedNoShow, now.UTC(),
		BookingStatusPaid, BookingStatusConfirmed,
		trade.SessionStatusPublished, trade.SessionStatusEnded, now.UTC(),
	)
	return res.RowsAffected, res.Error
}
