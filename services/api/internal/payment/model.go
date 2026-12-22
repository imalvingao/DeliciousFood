package payment

import (
	"encoding/json"
	"time"
)

// 订单状态（与 0005_bookings_payments_worker 迁移 CHECK 约束一致）。
const (
	BookingStatusPendingPayment = "pending_payment"
	BookingStatusPaid           = "paid"
	BookingStatusConfirmed      = "confirmed"
	BookingStatusRedeemed       = "redeemed"
	BookingStatusCancelled      = "cancelled"
	BookingStatusExpired        = "expired"
	BookingStatusRefundPending  = "refund_pending"
	BookingStatusRefunded       = "refunded"
	BookingStatusClosedNoShow   = "closed_no_show"
)

// 支付单状态。
const (
	PaymentStatusPending           = "pending"
	PaymentStatusPaid              = "paid"
	PaymentStatusFailed            = "failed"
	PaymentStatusExpired           = "expired"
	PaymentStatusRefunded          = "refunded"
	PaymentStatusPartiallyRefunded = "partially_refunded"
)

// 退款单状态（DB 以 success 存储，API 映射为 succeeded）。
const (
	RefundStatusPending    = "pending"
	RefundStatusProcessing = "processing"
	RefundStatusSuccess    = "success"
	RefundStatusFailed     = "failed"
	RefundStatusCancelled  = "cancelled"
)

// 支付渠道。
const (
	ProviderMock   = "mock"
	ProviderWechat = "wechat"
)

// 核销方式。
const (
	RedeemMethodMerchantScan = "merchant_scan"
	RedeemMethodStaffConfirm = "staff_confirm"
)

// 对账异常类型。
const (
	ReconcileLateCallback   = "late_callback"
	ReconcileAmountMismatch = "amount_mismatch"
	ReconcileOrphanCallback = "orphan_callback"
	ReconcileRefundFailed   = "refund_failed"
)

// 对账工单状态。
const (
	ReconcileStatusOpen     = "open"
	ReconcileStatusResolved = "resolved"
	ReconcileStatusIgnored  = "ignored"
)

// Outbox 任务状态（DB 口径）。
const (
	OutboxStatusPending   = "pending"
	OutboxStatusRunning   = "running"
	OutboxStatusSucceeded = "succeeded"
	OutboxStatusDead      = "dead"
)

// Outbox 任务类型。
const (
	TaskMockPaymentCallback = "mock_payment_callback"
	TaskRefundExecute       = "refund.execute"
)

// Booking 是 booking 表映射。
type Booking struct {
	ID                      string     `gorm:"column:id;primaryKey"`
	BookingNo               string     `gorm:"column:booking_no"`
	MerchantID              string     `gorm:"column:merchant_id"`
	CityID                  string     `gorm:"column:city_id"`
	UserID                  string     `gorm:"column:user_id"`
	SessionID               string     `gorm:"column:session_id"`
	SlotID                  *string    `gorm:"column:slot_id"`
	Status                  string     `gorm:"column:status"`
	PartySize               int        `gorm:"column:party_size"`
	ContactName             *string    `gorm:"column:contact_name"`
	ContactPhoneMasked      *string    `gorm:"column:contact_phone_masked"`
	Remark                  *string    `gorm:"column:remark"`
	DepositFen              int        `gorm:"column:deposit_fen"`
	TotalAmountFen          int        `gorm:"column:total_amount_fen"`
	RefundedAmountFen       int        `gorm:"column:refunded_amount_fen"`
	RuleSnapshotJSON        *string    `gorm:"column:rule_snapshot_json"`
	LocationSnapshotJSON    *string    `gorm:"column:location_snapshot_json"`
	SessionStartAtSnapshot  *time.Time `gorm:"column:session_start_at_snapshot"`
	PendingChangeNoticeJSON *string    `gorm:"column:pending_change_notice_json"`
	IdempotencyKey          string     `gorm:"column:idempotency_key"`
	RequestHash             *string    `gorm:"column:request_hash"`
	RefundFromStatus        *string    `gorm:"column:refund_from_status"`
	InventoryReleasedAt     *time.Time `gorm:"column:inventory_released_at"`
	CancelReason            *string    `gorm:"column:cancel_reason"`
	ExpiresAt               *time.Time `gorm:"column:expires_at"`
	PaidAt                  *time.Time `gorm:"column:paid_at"`
	ConfirmedAt             *time.Time `gorm:"column:confirmed_at"`
	CancelledAt             *time.Time `gorm:"column:cancelled_at"`
	RedeemedAt              *time.Time `gorm:"column:redeemed_at"`
	RefundedAt              *time.Time `gorm:"column:refunded_at"`
	CreatedAt               time.Time  `gorm:"column:created_at"`
	UpdatedAt               time.Time  `gorm:"column:updated_at"`
}

// TableName 返回数据库表名。
func (Booking) TableName() string { return "booking" }

// BookingItem 是 booking_item 表映射。
type BookingItem struct {
	ID                string    `gorm:"column:id;primaryKey"`
	BookingID         string    `gorm:"column:booking_id"`
	SessionMenuItemID string    `gorm:"column:session_menu_item_id"`
	DishID            string    `gorm:"column:dish_id"`
	DishNameSnapshot  string    `gorm:"column:dish_name_snapshot"`
	Qty               int       `gorm:"column:qty"`
	UnitPriceFen      int       `gorm:"column:unit_price_fen"`
	PriceFen          int       `gorm:"column:price_fen"`
	AmountFen         int       `gorm:"column:amount_fen"`
	CreatedAt         time.Time `gorm:"column:created_at"`
	UpdatedAt         time.Time `gorm:"column:updated_at"`
}

// TableName 返回数据库表名。
func (BookingItem) TableName() string { return "booking_item" }

// Payment 是 payment 表映射。
type Payment struct {
	ID            string     `gorm:"column:id;primaryKey"`
	BookingID     string     `gorm:"column:booking_id"`
	MerchantID    string     `gorm:"column:merchant_id"`
	Provider      string     `gorm:"column:provider"`
	AmountFen     int        `gorm:"column:amount_fen"`
	Status        string     `gorm:"column:status"`
	ExternalRef   *string    `gorm:"column:external_ref"`
	PendingKey    *string    `gorm:"column:pending_key"`
	TransactionID *string    `gorm:"column:transaction_id"`
	ParamsJSON    *string    `gorm:"column:params_json"`
	PaidAt        *time.Time `gorm:"column:paid_at"`
	CreatedAt     time.Time  `gorm:"column:created_at"`
	UpdatedAt     time.Time  `gorm:"column:updated_at"`
}

// TableName 返回数据库表名。
func (Payment) TableName() string { return "payment" }

// Refund 是 refund 表映射。
type Refund struct {
	ID             string     `gorm:"column:id;primaryKey"`
	PaymentID      string     `gorm:"column:payment_id"`
	BookingID      string     `gorm:"column:booking_id"`
	MerchantID     string     `gorm:"column:merchant_id"`
	Provider       string     `gorm:"column:provider"`
	ExternalRef    *string    `gorm:"column:external_ref"`
	RefundNo       string     `gorm:"column:refund_no"`
	AmountFen      int        `gorm:"column:amount_fen"`
	Reason         *string    `gorm:"column:reason"`
	Status         string     `gorm:"column:status"`
	RequestedBy    string     `gorm:"column:requested_by"`
	ApprovedBy     *string    `gorm:"column:approved_by"`
	IdempotencyKey string     `gorm:"column:idempotency_key"`
	RequestedAt    *time.Time `gorm:"column:requested_at"`
	CompletedAt    *time.Time `gorm:"column:completed_at"`
	CreatedAt      time.Time  `gorm:"column:created_at"`
	UpdatedAt      time.Time  `gorm:"column:updated_at"`
}

// TableName 返回数据库表名。
func (Refund) TableName() string { return "refund" }

// Redemption 是 redemption 表映射。
type Redemption struct {
	ID         string    `gorm:"column:id;primaryKey"`
	BookingID  string    `gorm:"column:booking_id"`
	MerchantID string    `gorm:"column:merchant_id"`
	CodeHash   *string   `gorm:"column:code_hash"`
	Code       *string   `gorm:"column:code"`
	Method     string    `gorm:"column:method"`
	RedeemedBy string    `gorm:"column:redeemed_by"`
	RedeemedAt time.Time `gorm:"column:redeemed_at"`
	CreatedAt  time.Time `gorm:"column:created_at"`
	UpdatedAt  time.Time `gorm:"column:updated_at"`
}

// TableName 返回数据库表名。
func (Redemption) TableName() string { return "redemption" }

// ReconcileCase 是 reconcile_case 表映射。
type ReconcileCase struct {
	ID                string     `gorm:"column:id;primaryKey"`
	Type              string     `gorm:"column:type"`
	Provider          string     `gorm:"column:provider"`
	ExternalRef       string     `gorm:"column:external_ref"`
	PaymentID         *string    `gorm:"column:payment_id"`
	BookingID         *string    `gorm:"column:booking_id"`
	ExpectedAmountFen *int       `gorm:"column:expected_amount_fen"`
	ActualAmountFen   *int       `gorm:"column:actual_amount_fen"`
	Status            string     `gorm:"column:status"`
	Resolution        *string    `gorm:"column:resolution"`
	ResolvedBy        *string    `gorm:"column:resolved_by"`
	ResolvedAt        *time.Time `gorm:"column:resolved_at"`
	PayloadJSON       *string    `gorm:"column:payload_json"`
	CreatedAt         time.Time  `gorm:"column:created_at"`
	UpdatedAt         time.Time  `gorm:"column:updated_at"`
}

// TableName 返回数据库表名。
func (ReconcileCase) TableName() string { return "reconcile_case" }

// OutboxTask 是 outbox_task 表映射。
type OutboxTask struct {
	ID             string     `gorm:"column:id;primaryKey"`
	TaskType       string     `gorm:"column:task_type"`
	AggregateType  string     `gorm:"column:aggregate_type"`
	AggregateID    string     `gorm:"column:aggregate_id"`
	PayloadJSON    *string    `gorm:"column:payload_json"`
	IdempotencyKey string     `gorm:"column:idempotency_key"`
	Status         string     `gorm:"column:status"`
	Attempts       int        `gorm:"column:attempts"`
	MaxAttempts    int        `gorm:"column:max_attempts"`
	NextRunAt      *time.Time `gorm:"column:next_run_at"`
	LockedBy       *string    `gorm:"column:locked_by"`
	LockedAt       *time.Time `gorm:"column:locked_at"`
	LastError      *string    `gorm:"column:last_error"`
	CreatedAt      time.Time  `gorm:"column:created_at"`
	UpdatedAt      time.Time  `gorm:"column:updated_at"`
}

// TableName 返回数据库表名。
func (OutboxTask) TableName() string { return "outbox_task" }

// RuleSnapshot 是下单时锁定的规则快照。
type RuleSnapshot struct {
	DepositRatioBp    int    `json:"deposit_ratio_bp"`
	CancelCutoffHours int    `json:"cancel_cutoff_hours"`
	RefundPolicyText  string `json:"refund_policy_text"`
	MissedPolicyText  string `json:"missed_policy_text"`
	RuleVersion       string `json:"rule_version"`
}

// DefaultRuleSnapshot 返回首期默认规则快照（订金 20%、不设取消截止线）。
func DefaultRuleSnapshot() RuleSnapshot {
	return RuleSnapshot{
		DepositRatioBp:    2000,
		CancelCutoffHours: 0,
		RefundPolicyText:  "开席前顾客通过小程序通知商户取消并通知到商户的，全额退还订金；商户取消或变更地点的，全额退还订金。",
		MissedPolicyText:  "开席后未到店（爽约）的，订金不予退还。",
		RuleVersion:       "v1",
	}
}

// AllowedBookingTransitions 定义订单状态机允许的迁移。
var AllowedBookingTransitions = map[string]map[string]bool{
	BookingStatusPendingPayment: {
		BookingStatusPaid: true, BookingStatusCancelled: true, BookingStatusExpired: true,
	},
	BookingStatusPaid: {
		BookingStatusConfirmed: true, BookingStatusRedeemed: true, BookingStatusCancelled: true,
		BookingStatusRefundPending: true, BookingStatusRefunded: true,
	},
	BookingStatusConfirmed: {
		BookingStatusRedeemed: true, BookingStatusCancelled: true, BookingStatusRefundPending: true,
		BookingStatusRefunded: true, BookingStatusClosedNoShow: true,
	},
	BookingStatusRedeemed: {
		BookingStatusRefundPending: true, BookingStatusRefunded: true,
	},
	BookingStatusRefundPending: {
		BookingStatusRefunded: true,
		// 部分退款完成后恢复原状态（已支付/已确认/已核销/爽约/已过期）
		BookingStatusPaid: true, BookingStatusConfirmed: true, BookingStatusRedeemed: true,
		BookingStatusClosedNoShow: true, BookingStatusExpired: true,
	},
	BookingStatusCancelled: {
		// 迟到回调自动退款后进入退款流程
		BookingStatusRefundPending: true, BookingStatusRefunded: true,
	},
	BookingStatusExpired: {
		BookingStatusRefundPending: true, BookingStatusRefunded: true,
	},
	BookingStatusClosedNoShow: {
		BookingStatusRefundPending: true, BookingStatusRefunded: true,
	},
	BookingStatusRefunded: {},
}

// CanTransitionBooking 判断订单状态迁移是否合法。
func CanTransitionBooking(from, to string) bool {
	if from == to {
		return false
	}
	return AllowedBookingTransitions[from][to]
}

// ComputeDepositFen 计算订金：ceil(total × ratioBp / 10000)。
func ComputeDepositFen(totalFen, ratioBp int) int {
	if totalFen <= 0 || ratioBp <= 0 {
		return 0
	}
	if ratioBp > 10000 {
		ratioBp = 10000
	}
	return (totalFen*ratioBp + 9999) / 10000
}

// ParseRuleSnapshot 解析规则快照 JSON；非法或缺少 rule_version 时返回默认快照。
func ParseRuleSnapshot(raw string) (RuleSnapshot, bool) {
	if raw == "" {
		return DefaultRuleSnapshot(), false
	}
	var rs RuleSnapshot
	if err := json.Unmarshal([]byte(raw), &rs); err != nil || rs.RuleVersion == "" {
		return DefaultRuleSnapshot(), false
	}
	if rs.DepositRatioBp < 0 || rs.DepositRatioBp > 10000 {
		rs.DepositRatioBp = 2000
	}
	return rs, true
}
