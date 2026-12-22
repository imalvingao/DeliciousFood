package billing

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
)

// Repo 是计费领域的 MySQL 仓储（GORM）。
// 所有方法通过 db.Conn(ctx, r.db) 取连接：ctx 携带事务时自动复用事务，否则使用默认连接。
type Repo struct {
	db *gorm.DB
}

// NewRepo 构造计费仓储。
func NewRepo(gdb *gorm.DB) *Repo { return &Repo{db: gdb} }

func (r *Repo) conn(ctx context.Context) *gorm.DB {
	return db.Conn(ctx, r.db)
}

// CityInfo 是结算所需的城市基础信息。
type CityInfo struct {
	ID         string `gorm:"column:id"`
	PlatformID string `gorm:"column:platform_id"`
	Timezone   string `gorm:"column:timezone"`
}

// MerchantInfo 是账单/账本所需的商户基础信息。
type MerchantInfo struct {
	ID         string  `gorm:"column:id"`
	PlatformID string  `gorm:"column:platform_id"`
	CityID     string  `gorm:"column:city_id"`
	AgentID    *string `gorm:"column:agent_id"`
}

// EffectiveMerchant 是某营业日满足有效营业日条件的商户聚合行。
type EffectiveMerchant struct {
	MerchantID       string `gorm:"column:merchant_id"`
	CityID           string `gorm:"column:city_id"`
	PaidBookingCount int    `gorm:"column:paid_booking_count"`
}

// BillFilter 是账单列表过滤条件。
type BillFilter struct {
	MerchantID  string
	CityID      string
	BusinessDay string
	From        string
	To          string
}

// LedgerFilter 是代理收益账本列表过滤条件。
type LedgerFilter struct {
	AgentID        string
	Status         string
	CityIDs        []string
	RestrictCities bool
}

// ---- 城市 / 平台 / 商户 ----

// ListActiveCities 列出全部启用城市（用于每日结算调度）。
func (r *Repo) ListActiveCities(ctx context.Context) ([]CityInfo, error) {
	var out []CityInfo
	err := r.conn(ctx).Raw(
		"SELECT id, platform_id, timezone FROM city WHERE status = ? ORDER BY id", "active",
	).Scan(&out).Error
	return out, err
}

// GetCityInfo 读取单个城市信息（不存在返回 nil）。
func (r *Repo) GetCityInfo(ctx context.Context, cityID string) (*CityInfo, error) {
	var rows []CityInfo
	err := r.conn(ctx).Raw(
		"SELECT id, platform_id, timezone FROM city WHERE id = ?", cityID,
	).Scan(&rows).Error
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return &rows[0], nil
}

// FirstPlatformID 返回平台 ID（单平台部署；无平台返回空串）。
func (r *Repo) FirstPlatformID(ctx context.Context) (string, error) {
	var ids []string
	if err := r.conn(ctx).Raw("SELECT id FROM platform ORDER BY id LIMIT 1").Scan(&ids).Error; err != nil {
		return "", err
	}
	if len(ids) == 0 {
		return "", nil
	}
	return ids[0], nil
}

// GetMerchantInfo 读取商户基础信息（不存在返回 nil）。
func (r *Repo) GetMerchantInfo(ctx context.Context, merchantID string) (*MerchantInfo, error) {
	var rows []MerchantInfo
	err := r.conn(ctx).Raw(
		"SELECT id, platform_id, city_id, agent_id FROM merchant WHERE id = ?", merchantID,
	).Scan(&rows).Error
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return &rows[0], nil
}

// ---- 费率版本 ----

// ListTariffs 列出平台全部费率版本（按费种、版本升序）。
func (r *Repo) ListTariffs(ctx context.Context, platformID string) ([]TariffVersion, error) {
	var out []TariffVersion
	err := r.conn(ctx).Where("platform_id = ?", platformID).
		Order("fee_type ASC, version ASC").Find(&out).Error
	return out, err
}

// GetTariffByID 按主键读取费率版本（不存在返回 nil）。
func (r *Repo) GetTariffByID(ctx context.Context, id string) (*TariffVersion, error) {
	return r.firstTariff(r.conn(ctx).Where("id = ?", id))
}

// GetTariffByVersion 按平台+费种+版本号读取费率版本（不存在返回 nil）。
func (r *Repo) GetTariffByVersion(ctx context.Context, platformID, feeType string, version int) (*TariffVersion, error) {
	return r.firstTariff(r.conn(ctx).Where(
		"platform_id = ? AND fee_type = ? AND version = ?", platformID, feeType, version))
}

// GetActiveTariff 读取当前生效费率：优先匹配 effective_from/effective_to 窗口，
// 无窗口内记录时回退到最新 active 版本（如未来生效版本）；均无返回 nil。
func (r *Repo) GetActiveTariff(ctx context.Context, platformID, feeType string, now time.Time) (*TariffVersion, error) {
	t, err := r.firstTariff(r.conn(ctx).
		Where("platform_id = ? AND fee_type = ? AND status = ? AND effective_from <= ? AND (effective_to IS NULL OR effective_to > ?)",
			platformID, feeType, TariffStatusActive, now, now).
		Order("version DESC"))
	if err != nil || t != nil {
		return t, err
	}
	return r.firstTariff(r.conn(ctx).
		Where("platform_id = ? AND fee_type = ? AND status = ?", platformID, feeType, TariffStatusActive).
		Order("version DESC"))
}

func (r *Repo) firstTariff(q *gorm.DB) (*TariffVersion, error) {
	var rows []TariffVersion
	if err := q.Limit(1).Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// MaxTariffVersion 返回平台+费种下的最大版本号（无记录返回 0）。
func (r *Repo) MaxTariffVersion(ctx context.Context, platformID, feeType string) (int, error) {
	var max *int
	err := r.conn(ctx).Raw(
		"SELECT MAX(version) FROM tariff_version WHERE platform_id = ? AND fee_type = ?",
		platformID, feeType,
	).Scan(&max).Error
	if err != nil || max == nil {
		return 0, err
	}
	return *max, nil
}

// CreateTariff 新增费率版本。
func (r *Repo) CreateTariff(ctx context.Context, t *TariffVersion) error {
	return r.conn(ctx).Create(t).Error
}

// RetireActiveTariffs 将平台+费种下当前 active 版本置为 retired 并写入 effective_to。
func (r *Repo) RetireActiveTariffs(ctx context.Context, platformID, feeType string, effectiveTo, now time.Time) error {
	return r.conn(ctx).Model(&TariffVersion{}).
		Where("platform_id = ? AND fee_type = ? AND status = ?", platformID, feeType, TariffStatusActive).
		Updates(map[string]any{
			"status":       TariffStatusRetired,
			"effective_to": effectiveTo,
			"updated_at":   now,
		}).Error
}

// ---- 有效营业日 ----

// ListEffectiveMerchantsOnDay 列出指定城市在营业日满足“有效营业日”条件的商户：
// 当日存在已发布营业场次（business_session.status=published）且该场次下至少 1 笔
// 状态为 paid/confirmed/redeemed 的订单。多场次同日按商户聚合为 1 行。
func (r *Repo) ListEffectiveMerchantsOnDay(ctx context.Context, cityID, day string) ([]EffectiveMerchant, error) {
	var out []EffectiveMerchant
	err := r.conn(ctx).Raw(`
SELECT s.merchant_id AS merchant_id,
       MIN(s.city_id) AS city_id,
       COUNT(DISTINCT b.id) AS paid_booking_count
FROM business_session s
JOIN booking b ON b.session_id = s.id
WHERE s.day = ? AND s.city_id = ?
  AND s.status = 'published'
  AND b.status IN ('paid','confirmed','redeemed')
GROUP BY s.merchant_id
ORDER BY s.merchant_id`, day, cityID).Scan(&out).Error
	return out, err
}

// IsMerchantDayEffective 判断某商户某营业日是否仍为有效营业日（跨该商户全部已发布场次）。
func (r *Repo) IsMerchantDayEffective(ctx context.Context, merchantID, day string) (bool, error) {
	var cnt int64
	err := r.conn(ctx).Raw(`
SELECT COUNT(*)
FROM business_session s
JOIN booking b ON b.session_id = s.id
WHERE s.merchant_id = ? AND s.day = ?
  AND s.status = 'published'
  AND b.status IN ('paid','confirmed','redeemed')`, merchantID, day).Scan(&cnt).Error
	return cnt > 0, err
}

// GetSessionDay 读取营业场次的营业日（YYYY-MM-DD）；场次不存在返回空串。
func (r *Repo) GetSessionDay(ctx context.Context, sessionID string) (string, error) {
	var rows []struct {
		Day time.Time `gorm:"column:day"`
	}
	if err := r.conn(ctx).Raw("SELECT day FROM business_session WHERE id = ?", sessionID).Scan(&rows).Error; err != nil {
		return "", err
	}
	if len(rows) == 0 {
		return "", nil
	}
	return rows[0].Day.Format("2006-01-02"), nil
}

// ---- 代理归属 ----

// GetActiveAgentBinding 读取商户当前有效代理绑定（merchant_agent_binding valid_to IS NULL 且 active）。
func (r *Repo) GetActiveAgentBinding(ctx context.Context, merchantID string, now time.Time) (string, error) {
	var agents []string
	err := r.conn(ctx).Raw(`
SELECT agent_id FROM merchant_agent_binding
WHERE merchant_id = ? AND status = 'active' AND valid_from <= ? AND (valid_to IS NULL OR valid_to > ?)
ORDER BY valid_from DESC LIMIT 1`, merchantID, now, now).Scan(&agents).Error
	if err != nil || len(agents) == 0 {
		return "", err
	}
	return agents[0], nil
}

// AgentCoversCity 判断代理是否处于 active 且在城市有生效授权（agent_city）。
func (r *Repo) AgentCoversCity(ctx context.Context, agentID, cityID string, now time.Time) (bool, error) {
	var cnt int64
	err := r.conn(ctx).Raw(`
SELECT COUNT(*)
FROM agent a
JOIN agent_city ac ON ac.agent_id = a.id
WHERE a.id = ? AND a.status = 'active'
  AND ac.city_id = ? AND ac.status = 'active'
  AND ac.valid_from <= ? AND (ac.valid_to IS NULL OR ac.valid_to > ?)`,
		agentID, cityID, now, now).Scan(&cnt).Error
	return cnt > 0, err
}

// ---- 营业日账单 ----

// GetBillByID 按主键读取账单（不存在返回 nil）。
func (r *Repo) GetBillByID(ctx context.Context, id string) (*ServiceDayBill, error) {
	return r.firstBill(r.conn(ctx).Where("id = ?", id))
}

// GetBillByIDForUpdate 在事务内按主键加排他锁读取账单。
func (r *Repo) GetBillByIDForUpdate(ctx context.Context, id string) (*ServiceDayBill, error) {
	return r.firstBill(r.conn(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id))
}

// GetBillByMerchantDayFee 按唯一业务键读取账单（不存在返回 nil）。
func (r *Repo) GetBillByMerchantDayFee(ctx context.Context, merchantID, day, feeType string) (*ServiceDayBill, error) {
	return r.firstBill(r.conn(ctx).Where(
		"merchant_id = ? AND business_day = ? AND fee_type = ?", merchantID, day, feeType))
}

func (r *Repo) firstBill(q *gorm.DB) (*ServiceDayBill, error) {
	var rows []ServiceDayBill
	if err := q.Limit(1).Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// ListBills 分页查询账单（按营业日倒序）。
func (r *Repo) ListBills(ctx context.Context, f BillFilter, offset, limit int) ([]ServiceDayBill, int64, error) {
	q := r.conn(ctx).Model(&ServiceDayBill{})
	if f.MerchantID != "" {
		q = q.Where("merchant_id = ?", f.MerchantID)
	}
	if f.CityID != "" {
		q = q.Where("city_id = ?", f.CityID)
	}
	if f.BusinessDay != "" {
		q = q.Where("business_day = ?", f.BusinessDay)
	}
	if f.From != "" {
		q = q.Where("business_day >= ?", f.From)
	}
	if f.To != "" {
		q = q.Where("business_day <= ?", f.To)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []ServiceDayBill
	if err := q.Order("business_day DESC, id DESC").Offset(offset).Limit(limit).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// CreateBill 新增账单；唯一键冲突由调用方识别并处理幂等。
func (r *Repo) CreateBill(ctx context.Context, b *ServiceDayBill) error {
	return r.conn(ctx).Create(b).Error
}

// UpdateBillFields 按主键更新账单字段。
func (r *Repo) UpdateBillFields(ctx context.Context, id string, fields map[string]any) error {
	return r.conn(ctx).Model(&ServiceDayBill{}).Where("id = ?", id).Updates(fields).Error
}

// ---- 账单调整单 ----

// InsertAdjustmentIfAbsent 幂等插入调整单：依赖唯一键 (bill_id,type,source_type,source_id)，
// 重复时返回 inserted=false 且不覆盖既有记录（ON DUPLICATE KEY UPDATE id = id）。
func (r *Repo) InsertAdjustmentIfAbsent(ctx context.Context, a *BillingAdjustment, now time.Time) (bool, error) {
	res := r.conn(ctx).Exec(`
INSERT INTO billing_adjustment
(id, bill_id, type, amount_fen, reason, source_type, source_id, status, approved_by, approved_at, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON DUPLICATE KEY UPDATE id = id`,
		a.ID, a.BillID, a.Type, a.AmountFen, a.Reason, a.SourceType, a.SourceID, a.Status,
		a.ApprovedBy, a.ApprovedAt, now, now)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

// GetAdjustmentByID 按主键读取调整单（不存在返回 nil）。
func (r *Repo) GetAdjustmentByID(ctx context.Context, id string) (*BillingAdjustment, error) {
	return r.firstAdjustment(r.conn(ctx).Where("id = ?", id))
}

// GetAdjustmentByIDForUpdate 在事务内按主键加排他锁读取调整单。
func (r *Repo) GetAdjustmentByIDForUpdate(ctx context.Context, id string) (*BillingAdjustment, error) {
	return r.firstAdjustment(r.conn(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id))
}

// GetAdjustmentByKey 按唯一业务键读取调整单（不存在返回 nil）。
func (r *Repo) GetAdjustmentByKey(ctx context.Context, billID, typ, sourceType, sourceID string) (*BillingAdjustment, error) {
	return r.firstAdjustment(r.conn(ctx).Where(
		"bill_id = ? AND type = ? AND source_type = ? AND source_id = ?", billID, typ, sourceType, sourceID))
}

func (r *Repo) firstAdjustment(q *gorm.DB) (*BillingAdjustment, error) {
	var rows []BillingAdjustment
	if err := q.Limit(1).Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// ListAdjustmentsByBill 列出租账单全部调整单（按创建时间升序）。
func (r *Repo) ListAdjustmentsByBill(ctx context.Context, billID string) ([]BillingAdjustment, error) {
	var out []BillingAdjustment
	err := r.conn(ctx).Where("bill_id = ?", billID).Order("created_at ASC, id ASC").Find(&out).Error
	return out, err
}

// UpdateAdjustmentFields 按主键更新调整单字段。
func (r *Repo) UpdateAdjustmentFields(ctx context.Context, id string, fields map[string]any) error {
	return r.conn(ctx).Model(&BillingAdjustment{}).Where("id = ?", id).Updates(fields).Error
}

// ---- 代理收益账本 ----

// InsertLedgerIfAbsent 幂等插入账本条目：依赖唯一键 (agent_id,type,source_id)，
// 重复时返回 inserted=false 且不覆盖既有记录。
func (r *Repo) InsertLedgerIfAbsent(ctx context.Context, l *AgentRevenueLedger, now time.Time) (bool, error) {
	var day any
	if l.BusinessDay != nil {
		day = l.BusinessDay.Format("2006-01-02")
	}
	res := r.conn(ctx).Exec(`
INSERT INTO agent_revenue_ledger
(id, agent_id, city_id, merchant_id, bill_id, rule_snapshot_json, base_amount_fen, type, status,
 amount_fen, source_type, source_id, business_day, confirmed_at, settled_at, note, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON DUPLICATE KEY UPDATE id = id`,
		l.ID, l.AgentID, l.CityID, l.MerchantID, l.BillID, string(l.RuleSnapshotJSON), l.BaseAmountFen,
		l.Type, l.Status, l.AmountFen, l.SourceType, l.SourceID, day, l.ConfirmedAt, l.SettledAt, l.Note, now, now)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

// GetLedgerByID 按主键读取账本条目（不存在返回 nil）。
func (r *Repo) GetLedgerByID(ctx context.Context, id string) (*AgentRevenueLedger, error) {
	return r.firstLedger(r.conn(ctx).Where("id = ?", id))
}

// GetLedgerByIDForUpdate 在事务内按主键加排他锁读取账本条目。
func (r *Repo) GetLedgerByIDForUpdate(ctx context.Context, id string) (*AgentRevenueLedger, error) {
	return r.firstLedger(r.conn(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id))
}

// GetLedgerBySource 按唯一业务键 (agent_id,type,source_id) 读取账本条目（不存在返回 nil）。
func (r *Repo) GetLedgerBySource(ctx context.Context, agentID, typ, sourceID string) (*AgentRevenueLedger, error) {
	return r.firstLedger(r.conn(ctx).Where(
		"agent_id = ? AND type = ? AND source_id = ?", agentID, typ, sourceID))
}

// GetLedgerByBill 读取账单关联的首条指定类型账本条目（不存在返回 nil）。
func (r *Repo) GetLedgerByBill(ctx context.Context, billID, typ string) (*AgentRevenueLedger, error) {
	return r.firstLedger(r.conn(ctx).Where("bill_id = ? AND type = ?", billID, typ).Order("created_at ASC, id ASC"))
}

func (r *Repo) firstLedger(q *gorm.DB) (*AgentRevenueLedger, error) {
	var rows []AgentRevenueLedger
	if err := q.Limit(1).Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// UpdateLedgerFields 按主键更新账本条目字段。
func (r *Repo) UpdateLedgerFields(ctx context.Context, id string, fields map[string]any) error {
	return r.conn(ctx).Model(&AgentRevenueLedger{}).Where("id = ?", id).Updates(fields).Error
}

// ListLedger 分页查询账本条目（按创建时间倒序）。
func (r *Repo) ListLedger(ctx context.Context, f LedgerFilter, offset, limit int) ([]AgentRevenueLedger, int64, error) {
	q := r.conn(ctx).Model(&AgentRevenueLedger{})
	if f.AgentID != "" {
		q = q.Where("agent_id = ?", f.AgentID)
	}
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	if f.RestrictCities {
		if len(f.CityIDs) == 0 {
			return []AgentRevenueLedger{}, 0, nil
		}
		q = q.Where("city_id IN ?", f.CityIDs)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []AgentRevenueLedger
	if err := q.Order("created_at DESC, id DESC").Offset(offset).Limit(limit).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// IsNotFound 判断是否为 gorm.ErrRecordNotFound（保留供服务层使用）。
func IsNotFound(err error) bool { return errors.Is(err, gorm.ErrRecordNotFound) }
