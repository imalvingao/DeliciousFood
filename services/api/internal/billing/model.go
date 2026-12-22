package billing

import (
	"strings"
	"time"
	_ "time/tzdata"
)

const (
	// FeeTypeSaasDayFee 是首期唯一计费类型：SaaS 日费。
	FeeTypeSaasDayFee = "saas_day_fee"
	// DefaultSaaSDayFeeFen 是首期 SaaS 日费默认金额（660 分 = 6.6 元/有效营业日）。
	DefaultSaaSDayFeeFen = 660
	// SettlementCutoffMinute 是城市本地时间每日结算的起始分钟（00:10）。
	SettlementCutoffMinute = 10
	// DefaultCityTimezone 是城市时区缺失/非法时的回退时区。
	DefaultCityTimezone = "Asia/Shanghai"
	// MaxReasonRunes 与 OpenAPI ReasonRequest / BillAdjustRequest.reason 的 maxLength 一致。
	MaxReasonRunes = 500
)

// tariff_version.status
const (
	TariffStatusDraft   = "draft"
	TariffStatusActive  = "active"
	TariffStatusRetired = "retired"
)

// service_day_bill.status
const (
	BillStatusPending   = "pending"
	BillStatusConfirmed = "confirmed"
	BillStatusWaived    = "waived"
	BillStatusInvoiced  = "invoiced"
	BillStatusPaid      = "paid"
	BillStatusCancelled = "cancelled"
)

// billing_adjustment.type / status / source_type
const (
	AdjustmentTypeRefundAdjust = "refund_adjust"
	AdjustmentTypeWaive        = "waive"
	AdjustmentTypeManual       = "manual"
)

const (
	AdjustmentStatusPending  = "pending"
	AdjustmentStatusApproved = "approved"
	AdjustmentStatusRejected = "rejected"
)

const (
	AdjustmentSourceRefund = "refund"
	AdjustmentSourceBill   = "bill"
	AdjustmentSourceManual = "manual"
)

// agent_revenue_ledger.type / status / source_type
const (
	LedgerTypeAccrual    = "accrual"
	LedgerTypeAdjustment = "adjustment"
	LedgerTypeSettlement = "settlement"
)

const (
	LedgerStatusPending   = "pending"
	LedgerStatusConfirmed = "confirmed"
	LedgerStatusSettled   = "settled"
	LedgerStatusReversed  = "reversed"
)

const (
	LedgerSourceServiceDayBill    = "service_day_bill"
	LedgerSourceBillingAdjustment = "billing_adjustment"
	LedgerSourceSettlementRequest = "settlement_request"
)

// TariffVersion 映射 tariff_version 表（费率版本）。
type TariffVersion struct {
	ID            string     `gorm:"column:id;primaryKey"`
	PlatformID    string     `gorm:"column:platform_id"`
	FeeType       string     `gorm:"column:fee_type"`
	Version       int        `gorm:"column:version"`
	AmountFen     int        `gorm:"column:amount_fen"`
	RatioBp       int        `gorm:"column:ratio_bp"`
	EffectiveFrom time.Time  `gorm:"column:effective_from"`
	EffectiveTo   *time.Time `gorm:"column:effective_to"`
	Status        string     `gorm:"column:status"`
	CreatedAt     time.Time  `gorm:"column:created_at"`
	UpdatedAt     time.Time  `gorm:"column:updated_at"`
}

func (TariffVersion) TableName() string { return "tariff_version" }

// ServiceDayBill 映射 service_day_bill 表（商户营业日账单）。
type ServiceDayBill struct {
	ID            string     `gorm:"column:id;primaryKey"`
	BillNo        string     `gorm:"column:bill_no"`
	MerchantID    string     `gorm:"column:merchant_id"`
	CityID        string     `gorm:"column:city_id"`
	BusinessDay   time.Time  `gorm:"column:business_day"`
	FeeType       string     `gorm:"column:fee_type"`
	TariffVersion int        `gorm:"column:tariff_version"`
	AmountFen     int        `gorm:"column:amount_fen"`
	AdjustmentFen int        `gorm:"column:adjustment_fen"`
	PayableFen    int        `gorm:"column:payable_fen"`
	Status        string     `gorm:"column:status"`
	ConfirmedAt   *time.Time `gorm:"column:confirmed_at"`
	PaidAt        *time.Time `gorm:"column:paid_at"`
	WaivedAt      *time.Time `gorm:"column:waived_at"`
	WaiveReason   *string    `gorm:"column:waive_reason"`
	CreatedAt     time.Time  `gorm:"column:created_at"`
	UpdatedAt     time.Time  `gorm:"column:updated_at"`
}

func (ServiceDayBill) TableName() string { return "service_day_bill" }

// BillingAdjustment 映射 billing_adjustment 表（账单调整单）。
type BillingAdjustment struct {
	ID         string     `gorm:"column:id;primaryKey"`
	BillID     string     `gorm:"column:bill_id"`
	Type       string     `gorm:"column:type"`
	AmountFen  int        `gorm:"column:amount_fen"`
	Reason     string     `gorm:"column:reason"`
	SourceType string     `gorm:"column:source_type"`
	SourceID   string     `gorm:"column:source_id"`
	Status     string     `gorm:"column:status"`
	ApprovedBy *string    `gorm:"column:approved_by"`
	ApprovedAt *time.Time `gorm:"column:approved_at"`
	CreatedAt  time.Time  `gorm:"column:created_at"`
	UpdatedAt  time.Time  `gorm:"column:updated_at"`
}

func (BillingAdjustment) TableName() string { return "billing_adjustment" }

// AgentRevenueLedger 映射 agent_revenue_ledger 表（代理收益账本）。
type AgentRevenueLedger struct {
	ID               string     `gorm:"column:id;primaryKey"`
	AgentID          string     `gorm:"column:agent_id"`
	CityID           string     `gorm:"column:city_id"`
	MerchantID       string     `gorm:"column:merchant_id"`
	BillID           *string    `gorm:"column:bill_id"`
	RuleSnapshotJSON []byte     `gorm:"column:rule_snapshot_json"`
	BaseAmountFen    int        `gorm:"column:base_amount_fen"`
	Type             string     `gorm:"column:type"`
	Status           string     `gorm:"column:status"`
	AmountFen        int        `gorm:"column:amount_fen"`
	SourceType       string     `gorm:"column:source_type"`
	SourceID         string     `gorm:"column:source_id"`
	BusinessDay      *time.Time `gorm:"column:business_day"`
	ConfirmedAt      *time.Time `gorm:"column:confirmed_at"`
	SettledAt        *time.Time `gorm:"column:settled_at"`
	Note             *string    `gorm:"column:note"`
	CreatedAt        time.Time  `gorm:"column:created_at"`
	UpdatedAt        time.Time  `gorm:"column:updated_at"`
}

func (AgentRevenueLedger) TableName() string { return "agent_revenue_ledger" }

// RuleSnapshot 是写入 agent_revenue_ledger.rule_snapshot_json 的规则快照结构。
// 仅增不改：后续费率/归属/比例调整不影响历史账本条目的可追溯性。
type RuleSnapshot struct {
	Kind          string    `json:"kind"`
	FeeType       string    `json:"fee_type,omitempty"`
	TariffVersion int       `json:"tariff_version,omitempty"`
	RatioBp       int       `json:"ratio_bp"`
	BaseAmountFen int       `json:"base_amount_fen"`
	BillID        string    `json:"bill_id,omitempty"`
	BillNo        string    `json:"bill_no,omitempty"`
	AdjustmentID  string    `json:"adjustment_id,omitempty"`
	BusinessDay   string    `json:"business_day,omitempty"`
	AgentID       string    `json:"agent_id,omitempty"`
	CityID        string    `json:"city_id,omitempty"`
	MerchantID    string    `json:"merchant_id,omitempty"`
	AmountFen     int       `json:"amount_fen,omitempty"`
	RequestedBy   string    `json:"requested_by,omitempty"`
	ComputedAt    time.Time `json:"computed_at"`
	Note          string    `json:"note,omitempty"`
	WorkerID      string    `json:"worker_id,omitempty"`
	RoundMode     string    `json:"round_mode,omitempty"`
}

// ParseCityTimezone 解析城市时区；空值或非法 IANA 名称回退到 Asia/Shanghai（再回退 UTC）。
func ParseCityTimezone(tz string) *time.Location {
	name := strings.TrimSpace(tz)
	if name == "" {
		name = DefaultCityTimezone
	}
	if loc, err := time.LoadLocation(name); err == nil && loc != nil {
		return loc
	}
	if loc, err := time.LoadLocation(DefaultCityTimezone); err == nil && loc != nil {
		return loc
	}
	return time.UTC
}

// IsSettlementDue 判断 now 在城市本地时间是否已过每日 00:10 结算门限。
func IsSettlementDue(now time.Time, loc *time.Location) bool {
	if loc == nil {
		loc = ParseCityTimezone("")
	}
	local := now.In(loc)
	return local.Hour()*60+local.Minute() >= SettlementCutoffMinute
}

// SettlementTargetDay 返回 now 在城市本地时区应当结算的营业日（本地日期 - 1 天，YYYY-MM-DD）。
func SettlementTargetDay(now time.Time, loc *time.Location) string {
	if loc == nil {
		loc = ParseCityTimezone("")
	}
	local := now.In(loc)
	start := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	return start.AddDate(0, 0, -1).Format("2006-01-02")
}

// ComputeBillNo 生成确定性账单号（≤64 字符）：SDF-<yyyymmdd>-<merchantID>。
func ComputeBillNo(merchantID, businessDay string) string {
	return "SDF-" + strings.ReplaceAll(businessDay, "-", "") + "-" + merchantID
}

// ComputeAgentShare 按基点计算代理收益：amount = base × ratio_bp / 10000（向下截断到分）。
// 负数 base（退款调整）同样按截断处理（向零取整）。
func ComputeAgentShare(baseAmountFen, ratioBp int) int {
	if baseAmountFen == 0 || ratioBp <= 0 {
		return 0
	}
	if ratioBp > 10000 {
		ratioBp = 10000
	}
	return int(int64(baseAmountFen) * int64(ratioBp) / 10000)
}

// CanTransitionBill 判断账单状态流转是否合法。
// pending → confirmed/waived/cancelled；confirmed → paid/waived/invoiced/cancelled；invoiced → paid/cancelled。
func CanTransitionBill(from, to string) bool {
	switch from {
	case BillStatusPending:
		return to == BillStatusConfirmed || to == BillStatusWaived || to == BillStatusCancelled
	case BillStatusConfirmed:
		return to == BillStatusPaid || to == BillStatusWaived || to == BillStatusInvoiced || to == BillStatusCancelled
	case BillStatusInvoiced:
		return to == BillStatusPaid || to == BillStatusCancelled
	default:
		return false
	}
}

// CanTransitionLedger 判断代理收益账本状态流转是否合法：
// pending → confirmed/reversed；confirmed → settled/reversed。
func CanTransitionLedger(from, to string) bool {
	switch from {
	case LedgerStatusPending:
		return to == LedgerStatusConfirmed || to == LedgerStatusReversed
	case LedgerStatusConfirmed:
		return to == LedgerStatusSettled || to == LedgerStatusReversed
	default:
		return false
	}
}

// CanTransitionAdjustment 判断调整单状态流转是否合法：pending → approved/rejected。
func CanTransitionAdjustment(from, to string) bool {
	return from == AdjustmentStatusPending && (to == AdjustmentStatusApproved || to == AdjustmentStatusRejected)
}

// normalizeReason 清理并校验原因文本：必填、长度 ≤ MaxReasonRunes（按字符计）。
func normalizeReason(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}
	if len([]rune(trimmed)) > MaxReasonRunes {
		return "", false
	}
	return trimmed, true
}
