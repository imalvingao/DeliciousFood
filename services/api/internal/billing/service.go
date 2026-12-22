package billing

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/audit"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/clock"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/dberr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/featureflag"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/idgen"
)

// Options 是计费服务构造选项。
type Options struct {
	// WorkerID 标识每日结算执行者（写入规则快照/审计，便于排障）。
	WorkerID string
}

// Service 编排费率、营业日账单、调整单与代理收益账本的业务规则。
type Service struct {
	repo     *Repo
	gdb      *gorm.DB
	clk      clock.Clock
	flags    *featureflag.Resolver
	workerID string
}

// NewService 构造计费服务；clk 为空时使用系统时钟，flags 为空时基于 gdb 构造默认解析器。
func NewService(repo *Repo, gdb *gorm.DB, clk clock.Clock, flags *featureflag.Resolver, opts Options) *Service {
	if clk == nil {
		clk = clock.System{}
	}
	if flags == nil && gdb != nil {
		flags = featureflag.NewResolver(gdb, nil)
	}
	return &Service{repo: repo, gdb: gdb, clk: clk, flags: flags, workerID: strings.TrimSpace(opts.WorkerID)}
}

func (s *Service) now() time.Time { return s.clk.Now().UTC() }

// Actor 是服务层审计主体：UserID 为 "system" 时记系统事件，其余记用户事件。
type Actor struct {
	UserID    string
	Role      string
	RequestID string
	IP        string
}

func systemActor() Actor { return Actor{UserID: "system", Role: "system"} }

func (a Actor) event(scopeType, scopeID, action, targetType, targetID string, before, after any) audit.Event {
	actorType := audit.ActorTypeUser
	if a.UserID == "" || a.UserID == "system" {
		actorType = audit.ActorTypeSystem
	}
	return audit.Event{
		ActorID:    a.UserID,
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

func approverID(actor Actor) *string {
	if actor.UserID == "" || actor.UserID == "system" {
		return nil
	}
	id := actor.UserID
	return &id
}

func (s *Service) flagEnabled(ctx context.Context, key string, scope featureflag.Scope) bool {
	if s.flags == nil {
		return false
	}
	return s.flags.Enabled(ctx, scope, key)
}

func mapErr(err error, conflictMsg string) error {
	if err == nil {
		return nil
	}
	return dberr.Map(err, conflictMsg, "")
}

// ---- 费率版本 ----

// TariffInput 是新建费率版本的入参。
type TariffInput struct {
	FeeType       string
	AmountFen     int
	RatioBp       int
	EffectiveFrom *time.Time
	Status        string // active / draft；空默认 active
}

// ListTariffs 列出当前平台全部费率版本。
func (s *Service) ListTariffs(ctx context.Context) ([]TariffVersion, error) {
	platformID, err := s.repo.FirstPlatformID(ctx)
	if err != nil {
		return nil, mapErr(err, "")
	}
	if platformID == "" {
		return []TariffVersion{}, nil
	}
	rows, err := s.repo.ListTariffs(ctx, platformID)
	if err != nil {
		return nil, mapErr(err, "")
	}
	if rows == nil {
		rows = []TariffVersion{}
	}
	return rows, nil
}

// CreateTariff 新建费率版本（同平台同费种版本号自增；active 版本会退役既有 active 版本）。
func (s *Service) CreateTariff(ctx context.Context, actor Actor, in TariffInput) (*TariffVersion, error) {
	if in.FeeType == "" {
		return nil, apperr.Validation("计费类型不能为空")
	}
	if in.FeeType != FeeTypeSaasDayFee {
		return nil, apperr.Validation("不支持的计费类型：" + in.FeeType)
	}
	if in.AmountFen < 0 {
		return nil, apperr.Validation("金额不能小于 0")
	}
	if in.RatioBp < 0 || in.RatioBp > 10000 {
		return nil, apperr.Validation("分成比例必须在 0 到 10000 基点之间")
	}
	status := strings.TrimSpace(in.Status)
	if status == "" {
		status = TariffStatusActive
	}
	if status != TariffStatusActive && status != TariffStatusDraft {
		return nil, apperr.Validation("费率版本状态仅支持 active 或 draft")
	}
	now := s.now()
	effectiveFrom := now
	if in.EffectiveFrom != nil && !in.EffectiveFrom.IsZero() {
		effectiveFrom = in.EffectiveFrom.UTC()
	}
	var created *TariffVersion
	err := db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		txCtx := db.TxContext(ctx, tx)
		platformID, err := s.repo.FirstPlatformID(txCtx)
		if err != nil {
			return err
		}
		if platformID == "" {
			return apperr.NotFound("平台不存在")
		}
		maxVersion, err := s.repo.MaxTariffVersion(txCtx, platformID, in.FeeType)
		if err != nil {
			return err
		}
		t := &TariffVersion{
			ID:            idgen.New(),
			PlatformID:    platformID,
			FeeType:       in.FeeType,
			Version:       maxVersion + 1,
			AmountFen:     in.AmountFen,
			RatioBp:       in.RatioBp,
			EffectiveFrom: effectiveFrom,
			Status:        status,
			CreatedAt:     now,
			UpdatedAt:     now,
		}
		if status == TariffStatusActive {
			if err := s.repo.RetireActiveTariffs(txCtx, platformID, in.FeeType, effectiveFrom, now); err != nil {
				return err
			}
		}
		if err := s.repo.CreateTariff(txCtx, t); err != nil {
			return err
		}
		created = t
		return audit.Record(txCtx, tx, actor.event("platform", platformID, "tariff.created", "tariff_version", t.ID, nil, tariffSnapshot(t)))
	})
	if err != nil {
		return nil, mapErr(err, "费率版本已存在")
	}
	return created, nil
}

// ensureActiveTariff 返回当前生效费率；若平台尚无任何 active 版本，则惰性创建 v(max+1)
// 首期默认费率（660 分、ratio_bp=0、active）。并发下通过唯一键 (platform_id,fee_type,version) 兜底。
func (s *Service) ensureActiveTariff(ctx context.Context, platformID string, now time.Time) (*TariffVersion, error) {
	if platformID == "" {
		return nil, apperr.NotFound("平台不存在")
	}
	t, err := s.repo.GetActiveTariff(ctx, platformID, FeeTypeSaasDayFee, now)
	if err != nil {
		return nil, err
	}
	if t != nil {
		return t, nil
	}
	var created *TariffVersion
	err = db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		txCtx := db.TxContext(ctx, tx)
		existing, err := s.repo.GetActiveTariff(txCtx, platformID, FeeTypeSaasDayFee, now)
		if err != nil {
			return err
		}
		if existing != nil {
			created = existing
			return nil
		}
		maxVersion, err := s.repo.MaxTariffVersion(txCtx, platformID, FeeTypeSaasDayFee)
		if err != nil {
			return err
		}
		t := &TariffVersion{
			ID:            idgen.New(),
			PlatformID:    platformID,
			FeeType:       FeeTypeSaasDayFee,
			Version:       maxVersion + 1,
			AmountFen:     DefaultSaaSDayFeeFen,
			RatioBp:       0,
			EffectiveFrom: now,
			Status:        TariffStatusActive,
			CreatedAt:     now,
			UpdatedAt:     now,
		}
		if err := s.repo.CreateTariff(txCtx, t); err != nil {
			return err
		}
		created = t
		return audit.Record(txCtx, tx, systemActor().event("platform", platformID, "tariff.seeded", "tariff_version", t.ID, nil, tariffSnapshot(t)))
	})
	if err != nil {
		if dberr.IsDuplicate(err) {
			again, readErr := s.repo.GetActiveTariff(ctx, platformID, FeeTypeSaasDayFee, now)
			if readErr == nil && again != nil {
				return again, nil
			}
		}
		return nil, err
	}
	return created, nil
}

// ---- 有效营业日 ----

// IsEffectiveBusinessDay 判断某商户某营业日是否为有效营业日。
func (s *Service) IsEffectiveBusinessDay(ctx context.Context, merchantID, day string) (bool, error) {
	if merchantID == "" {
		return false, apperr.Validation("商户 ID 不能为空")
	}
	if _, err := time.Parse("2006-01-02", day); err != nil {
		return false, apperr.Validation("营业日格式需为 YYYY-MM-DD")
	}
	ok, err := s.repo.IsMerchantDayEffective(ctx, merchantID, day)
	if err != nil {
		return false, mapErr(err, "")
	}
	return ok, nil
}

// ---- 每日结算（Worker） ----

// SettlementResult 汇总一次每日结算扫描的结果。
type SettlementResult struct {
	CitiesTotal        int `json:"cities_total"`
	CitiesDue          int `json:"cities_due"`
	CitiesSkipped      int `json:"cities_skipped"`
	MerchantsEvaluated int `json:"merchants_evaluated"`
	BillsCreated       int `json:"bills_created"`
	BillsExisting      int `json:"bills_existing"`
	BillsSkippedByFlag int `json:"bills_skipped_by_flag"`
}

// RunDailySettlement 扫描全部启用城市：对本地时间已过 00:10 的城市结算其昨日营业日，
// 为每个有效营业日商户幂等生成 1 条 pending 账单。重复执行安全（唯一键兜底）。
func (s *Service) RunDailySettlement(ctx context.Context) (SettlementResult, error) {
	var res SettlementResult
	now := s.now()
	cities, err := s.repo.ListActiveCities(ctx)
	if err != nil {
		return res, mapErr(err, "")
	}
	res.CitiesTotal = len(cities)
	var fallbackPlatform string
	for _, city := range cities {
		loc := ParseCityTimezone(city.Timezone)
		if !IsSettlementDue(now, loc) {
			res.CitiesSkipped++
			continue
		}
		res.CitiesDue++
		day := SettlementTargetDay(now, loc)
		merchants, err := s.repo.ListEffectiveMerchantsOnDay(ctx, city.ID, day)
		if err != nil {
			return res, mapErr(err, "")
		}
		if len(merchants) == 0 {
			continue
		}
		platformID := city.PlatformID
		if platformID == "" {
			if fallbackPlatform == "" {
				fallbackPlatform, err = s.repo.FirstPlatformID(ctx)
				if err != nil {
					return res, mapErr(err, "")
				}
			}
			platformID = fallbackPlatform
		}
		var tariff *TariffVersion
		for _, m := range merchants {
			res.MerchantsEvaluated++
			if !s.flagEnabled(ctx, featureflag.BillingSaaSFee, featureflag.Scope{CityID: city.ID, MerchantID: m.MerchantID}) {
				res.BillsSkippedByFlag++
				continue
			}
			if tariff == nil {
				tariff, err = s.ensureActiveTariff(ctx, platformID, now)
				if err != nil {
					return res, mapErr(err, "")
				}
			}
			created, existed, err := s.generateBill(ctx, m.MerchantID, city.ID, day, tariff, now)
			if err != nil {
				return res, mapErr(err, "")
			}
			if created {
				res.BillsCreated++
			}
			if existed {
				res.BillsExisting++
			}
		}
	}
	return res, nil
}

func (s *Service) generateBill(ctx context.Context, merchantID, cityID, day string, tariff *TariffVersion, now time.Time) (created, existed bool, err error) {
	billNo := ComputeBillNo(merchantID, day)
	err = db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		txCtx := db.TxContext(ctx, tx)
		existing, err := s.repo.GetBillByMerchantDayFee(txCtx, merchantID, day, FeeTypeSaasDayFee)
		if err != nil {
			return err
		}
		if existing != nil {
			existed = true
			return nil
		}
		dayTime, parseErr := time.Parse("2006-01-02", day)
		if parseErr != nil {
			return apperr.Validation("营业日格式需为 YYYY-MM-DD")
		}
		bill := &ServiceDayBill{
			ID:            idgen.New(),
			BillNo:        billNo,
			MerchantID:    merchantID,
			CityID:        cityID,
			BusinessDay:   dayTime,
			FeeType:       FeeTypeSaasDayFee,
			TariffVersion: tariff.Version,
			AmountFen:     tariff.AmountFen,
			AdjustmentFen: 0,
			PayableFen:    tariff.AmountFen,
			Status:        BillStatusPending,
			CreatedAt:     now,
			UpdatedAt:     now,
		}
		if err := s.repo.CreateBill(txCtx, bill); err != nil {
			return err
		}
		created = true
		return audit.Record(txCtx, tx, systemActor().event("merchant", merchantID, "bill.generated", "service_day_bill", bill.ID, nil, billSnapshot(bill)))
	})
	if err != nil {
		if dberr.IsDuplicate(err) {
			return false, true, nil
		}
		// 事务回滚后 created 标记不可信。
		created = false
		return false, false, err
	}
	return created, existed, nil
}

// ---- 账单查询与流转 ----

// ListMerchantBills 商户账单列表（from/to 为营业日闭区间，YYYY-MM-DD）。
func (s *Service) ListMerchantBills(ctx context.Context, merchantID, from, to string, offset, limit int) ([]ServiceDayBill, int64, error) {
	return s.ListBills(ctx, BillFilter{MerchantID: merchantID, From: from, To: to}, offset, limit)
}

// ListBills 管理员账单列表。
func (s *Service) ListBills(ctx context.Context, f BillFilter, offset, limit int) ([]ServiceDayBill, int64, error) {
	rows, total, err := s.repo.ListBills(ctx, f, offset, limit)
	if err != nil {
		return nil, 0, mapErr(err, "")
	}
	return rows, total, nil
}

// ConfirmBill 确认账单：pending → confirmed；已确认幂等返回。
func (s *Service) ConfirmBill(ctx context.Context, actor Actor, billID string) (*ServiceDayBill, error) {
	now := s.now()
	var out *ServiceDayBill
	err := db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		txCtx := db.TxContext(ctx, tx)
		b, err := s.repo.GetBillByIDForUpdate(txCtx, billID)
		if err != nil {
			return err
		}
		if b == nil {
			return apperr.NotFound("账单不存在")
		}
		if b.Status == BillStatusConfirmed {
			out = b
			return nil
		}
		if !CanTransitionBill(b.Status, BillStatusConfirmed) {
			return apperr.InvalidStateTransition(b.Status, BillStatusConfirmed, "账单当前状态不允许确认")
		}
		before := billSnapshot(b)
		if err := s.repo.UpdateBillFields(txCtx, b.ID, map[string]any{
			"status": BillStatusConfirmed, "confirmed_at": now, "updated_at": now,
		}); err != nil {
			return err
		}
		b.Status = BillStatusConfirmed
		b.ConfirmedAt = &now
		b.UpdatedAt = now
		out = b
		return audit.Record(txCtx, tx, actor.event("merchant", b.MerchantID, "bill.confirmed", "service_day_bill", b.ID, before, billSnapshot(b)))
	})
	if err != nil {
		return nil, mapErr(err, "账单状态冲突")
	}
	return out, nil
}

// MarkBillPaid 标记已支付：confirmed/invoiced → paid；支付后按 agent_revenue.enabled 记提代理收益。
func (s *Service) MarkBillPaid(ctx context.Context, actor Actor, billID string) (*ServiceDayBill, error) {
	now := s.now()
	var out *ServiceDayBill
	err := db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		txCtx := db.TxContext(ctx, tx)
		b, err := s.repo.GetBillByIDForUpdate(txCtx, billID)
		if err != nil {
			return err
		}
		if b == nil {
			return apperr.NotFound("账单不存在")
		}
		if b.Status == BillStatusPaid {
			out = b
			return nil
		}
		if !CanTransitionBill(b.Status, BillStatusPaid) {
			return apperr.InvalidStateTransition(b.Status, BillStatusPaid, "账单当前状态不允许标记已支付")
		}
		before := billSnapshot(b)
		if err := s.repo.UpdateBillFields(txCtx, b.ID, map[string]any{
			"status": BillStatusPaid, "paid_at": now, "updated_at": now,
		}); err != nil {
			return err
		}
		b.Status = BillStatusPaid
		b.PaidAt = &now
		b.UpdatedAt = now
		out = b
		if err := audit.Record(txCtx, tx, actor.event("merchant", b.MerchantID, "bill.paid", "service_day_bill", b.ID, before, billSnapshot(b))); err != nil {
			return err
		}
		return s.accrueForBill(txCtx, tx, b, now)
	})
	if err != nil {
		return nil, mapErr(err, "账单状态冲突")
	}
	return out, nil
}

// WaiveBill 豁免账单：pending/confirmed → waived（应付清零，记录 waive 调整单）。
func (s *Service) WaiveBill(ctx context.Context, actor Actor, billID, reason string) (*ServiceDayBill, error) {
	cleanReason, ok := normalizeReason(reason)
	if !ok {
		return nil, apperr.Validation("豁免原因不能为空且不超过 500 个字符")
	}
	now := s.now()
	var out *ServiceDayBill
	err := db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		txCtx := db.TxContext(ctx, tx)
		b, err := s.repo.GetBillByIDForUpdate(txCtx, billID)
		if err != nil {
			return err
		}
		if b == nil {
			return apperr.NotFound("账单不存在")
		}
		if b.Status == BillStatusWaived {
			out = b
			return nil
		}
		if !CanTransitionBill(b.Status, BillStatusWaived) {
			return apperr.InvalidStateTransition(b.Status, BillStatusWaived, "账单当前状态不允许豁免")
		}
		before := billSnapshot(b)
		adj := &BillingAdjustment{
			ID:         idgen.New(),
			BillID:     b.ID,
			Type:       AdjustmentTypeWaive,
			AmountFen:  -b.PayableFen,
			Reason:     cleanReason,
			SourceType: AdjustmentSourceBill,
			SourceID:   b.ID,
			Status:     AdjustmentStatusApproved,
			ApprovedBy: approverID(actor),
			ApprovedAt: &now,
		}
		if _, err := s.repo.InsertAdjustmentIfAbsent(txCtx, adj, now); err != nil {
			return err
		}
		if err := s.repo.UpdateBillFields(txCtx, b.ID, map[string]any{
			"status":         BillStatusWaived,
			"waived_at":      now,
			"waive_reason":   cleanReason,
			"adjustment_fen": -b.AmountFen,
			"payable_fen":    0,
			"updated_at":     now,
		}); err != nil {
			return err
		}
		b.Status = BillStatusWaived
		b.WaivedAt = &now
		b.WaiveReason = &cleanReason
		b.AdjustmentFen = -b.AmountFen
		b.PayableFen = 0
		b.UpdatedAt = now
		out = b
		return audit.Record(txCtx, tx, actor.event("merchant", b.MerchantID, "bill.waived", "service_day_bill", b.ID, before,
			map[string]any{"bill": billSnapshot(b), "adjustment": adjustmentSnapshot(adj)}))
	})
	if err != nil {
		return nil, mapErr(err, "账单状态冲突")
	}
	return out, nil
}

// AdjustBill 平台人工调整账单（立即生效并记录 approved 的 manual 调整单）。
func (s *Service) AdjustBill(ctx context.Context, actor Actor, billID string, adjustmentFen int, reason string) (*ServiceDayBill, error) {
	if adjustmentFen == 0 {
		return nil, apperr.Validation("调整金额不能为 0")
	}
	cleanReason, ok := normalizeReason(reason)
	if !ok {
		return nil, apperr.Validation("调整原因不能为空且不超过 500 个字符")
	}
	now := s.now()
	var out *ServiceDayBill
	err := db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		txCtx := db.TxContext(ctx, tx)
		b, err := s.repo.GetBillByIDForUpdate(txCtx, billID)
		if err != nil {
			return err
		}
		if b == nil {
			return apperr.NotFound("账单不存在")
		}
		if b.Status == BillStatusWaived || b.Status == BillStatusCancelled {
			return apperr.RuleViolation("账单当前状态不允许调整")
		}
		newAdjustment := b.AdjustmentFen + adjustmentFen
		newPayable := b.AmountFen + newAdjustment
		if newPayable < 0 {
			return apperr.Validation("调整后应付金额不能小于 0")
		}
		adjID := idgen.New()
		adj := &BillingAdjustment{
			ID:         adjID,
			BillID:     b.ID,
			Type:       AdjustmentTypeManual,
			AmountFen:  adjustmentFen,
			Reason:     cleanReason,
			SourceType: AdjustmentSourceManual,
			SourceID:   adjID,
			Status:     AdjustmentStatusApproved,
			ApprovedBy: approverID(actor),
			ApprovedAt: &now,
		}
		inserted, err := s.repo.InsertAdjustmentIfAbsent(txCtx, adj, now)
		if err != nil {
			return err
		}
		if !inserted {
			return apperr.Conflict("调整记录已存在")
		}
		before := billSnapshot(b)
		if err := s.repo.UpdateBillFields(txCtx, b.ID, map[string]any{
			"adjustment_fen": newAdjustment,
			"payable_fen":    newPayable,
			"updated_at":     now,
		}); err != nil {
			return err
		}
		b.AdjustmentFen = newAdjustment
		b.PayableFen = newPayable
		b.UpdatedAt = now
		out = b
		if err := audit.Record(txCtx, tx, actor.event("merchant", b.MerchantID, "bill.adjusted", "service_day_bill", b.ID, before,
			map[string]any{"bill": billSnapshot(b), "adjustment": adjustmentSnapshot(adj)})); err != nil {
			return err
		}
		if b.Status == BillStatusPaid {
			return s.recordLedgerAdjustment(txCtx, tx, b, adj, actor, now)
		}
		return nil
	})
	if err != nil {
		return nil, mapErr(err, "账单状态冲突")
	}
	return out, nil
}

// ---- 账单调整审核（内部服务能力；OpenAPI 未暴露独立审批接口） ----

// ApproveAdjustment 审批通过 pending 调整单并应用到账单；已支付账单同步记负向/正向代理收益调整。
func (s *Service) ApproveAdjustment(ctx context.Context, actor Actor, adjustmentID string) (*BillingAdjustment, error) {
	now := s.now()
	var out *BillingAdjustment
	err := db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		txCtx := db.TxContext(ctx, tx)
		adj, err := s.repo.GetAdjustmentByIDForUpdate(txCtx, adjustmentID)
		if err != nil {
			return err
		}
		if adj == nil {
			return apperr.NotFound("调整单不存在")
		}
		if adj.Status == AdjustmentStatusApproved {
			out = adj
			return nil
		}
		if !CanTransitionAdjustment(adj.Status, AdjustmentStatusApproved) {
			return apperr.InvalidStateTransition(adj.Status, AdjustmentStatusApproved, "调整单当前状态不允许审批通过")
		}
		b, err := s.repo.GetBillByIDForUpdate(txCtx, adj.BillID)
		if err != nil {
			return err
		}
		if b == nil {
			return apperr.NotFound("账单不存在")
		}
		if b.Status == BillStatusWaived || b.Status == BillStatusCancelled {
			return apperr.RuleViolation("账单当前状态不允许调整")
		}
		newAdjustment := b.AdjustmentFen + adj.AmountFen
		newPayable := b.AmountFen + newAdjustment
		if newPayable < 0 {
			return apperr.Validation("调整后应付金额不能小于 0")
		}
		adjBefore := adjustmentSnapshot(adj)
		if err := s.repo.UpdateAdjustmentFields(txCtx, adj.ID, map[string]any{
			"status":      AdjustmentStatusApproved,
			"approved_by": approverID(actor),
			"approved_at": now,
			"updated_at":  now,
		}); err != nil {
			return err
		}
		if err := s.repo.UpdateBillFields(txCtx, b.ID, map[string]any{
			"adjustment_fen": newAdjustment,
			"payable_fen":    newPayable,
			"updated_at":     now,
		}); err != nil {
			return err
		}
		adj.Status = AdjustmentStatusApproved
		adj.ApprovedBy = approverID(actor)
		adj.ApprovedAt = &now
		adj.UpdatedAt = now
		b.AdjustmentFen = newAdjustment
		b.PayableFen = newPayable
		b.UpdatedAt = now
		out = adj
		if err := audit.Record(txCtx, tx, actor.event("merchant", b.MerchantID, "billing_adjustment.approved", "billing_adjustment", adj.ID, adjBefore,
			map[string]any{"adjustment": adjustmentSnapshot(adj), "bill": billSnapshot(b)})); err != nil {
			return err
		}
		if b.Status == BillStatusPaid {
			return s.recordLedgerAdjustment(txCtx, tx, b, adj, actor, now)
		}
		return nil
	})
	if err != nil {
		return nil, mapErr(err, "调整单状态冲突")
	}
	return out, nil
}

// RejectAdjustment 驳回 pending 调整单（不改变账单金额）。
func (s *Service) RejectAdjustment(ctx context.Context, actor Actor, adjustmentID string) (*BillingAdjustment, error) {
	now := s.now()
	var out *BillingAdjustment
	err := db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		txCtx := db.TxContext(ctx, tx)
		adj, err := s.repo.GetAdjustmentByIDForUpdate(txCtx, adjustmentID)
		if err != nil {
			return err
		}
		if adj == nil {
			return apperr.NotFound("调整单不存在")
		}
		if adj.Status == AdjustmentStatusRejected {
			out = adj
			return nil
		}
		if !CanTransitionAdjustment(adj.Status, AdjustmentStatusRejected) {
			return apperr.InvalidStateTransition(adj.Status, AdjustmentStatusRejected, "调整单当前状态不允许驳回")
		}
		before := adjustmentSnapshot(adj)
		if err := s.repo.UpdateAdjustmentFields(txCtx, adj.ID, map[string]any{
			"status":      AdjustmentStatusRejected,
			"approved_by": approverID(actor),
			"approved_at": now,
			"updated_at":  now,
		}); err != nil {
			return err
		}
		adj.Status = AdjustmentStatusRejected
		adj.ApprovedBy = approverID(actor)
		adj.ApprovedAt = &now
		adj.UpdatedAt = now
		out = adj
		bill, err := s.repo.GetBillByID(txCtx, adj.BillID)
		if err != nil {
			return err
		}
		scopeID := ""
		if bill != nil {
			scopeID = bill.MerchantID
		}
		return audit.Record(txCtx, tx, actor.event("merchant", scopeID, "billing_adjustment.rejected", "billing_adjustment", adj.ID, before, adjustmentSnapshot(adj)))
	})
	if err != nil {
		return nil, mapErr(err, "调整单状态冲突")
	}
	return out, nil
}

// ListBillAdjustments 列出账单全部调整单。
func (s *Service) ListBillAdjustments(ctx context.Context, billID string) ([]BillingAdjustment, error) {
	rows, err := s.repo.ListAdjustmentsByBill(ctx, billID)
	if err != nil {
		return nil, mapErr(err, "")
	}
	return rows, nil
}

// ---- 退款联动（在退款成功同一事务内由 payment 模块回调） ----

// RefundSuccessEvent 是退款成功事务内的计费钩子事件（字段与 payment.RefundSuccessEvent 对应）。
type RefundSuccessEvent struct {
	MerchantID string
	BookingID  string
	SessionID  string
	RefundID   string
	PaymentID  string
	AmountFen  int
	Now        time.Time
}

// HandleRefundSuccess 处理退款成功事件：若该笔退款导致对应营业日不再有效（无任何已发布场次下
// 的 paid/confirmed/redeemed 订单），则为该营业日账单生成 pending 的 billing_adjustment
// (type=refund_adjust, amount=-amount)。同事务内执行，错误会回滚退款事务。
// 无账单/仍有效/账单已豁免或取消时均为 no-op。
func (s *Service) HandleRefundSuccess(ctx context.Context, tx *gorm.DB, ev RefundSuccessEvent) error {
	if tx != nil {
		ctx = db.TxContext(ctx, tx)
	}
	if ev.MerchantID == "" || ev.SessionID == "" || ev.RefundID == "" {
		return nil
	}
	day, err := s.repo.GetSessionDay(ctx, ev.SessionID)
	if err != nil {
		return err
	}
	if day == "" {
		return nil
	}
	bill, err := s.repo.GetBillByMerchantDayFee(ctx, ev.MerchantID, day, FeeTypeSaasDayFee)
	if err != nil {
		return err
	}
	if bill == nil {
		return nil
	}
	if bill.Status == BillStatusWaived || bill.Status == BillStatusCancelled {
		return nil
	}
	effective, err := s.repo.IsMerchantDayEffective(ctx, ev.MerchantID, day)
	if err != nil {
		return err
	}
	if effective {
		return nil
	}
	now := ev.Now.UTC()
	if now.IsZero() {
		now = s.now()
	}
	adj := &BillingAdjustment{
		ID:         idgen.New(),
		BillID:     bill.ID,
		Type:       AdjustmentTypeRefundAdjust,
		AmountFen:  -bill.AmountFen,
		Reason:     "退款导致营业日 " + day + " 不再有效（退款单 " + ev.RefundID + "）",
		SourceType: AdjustmentSourceRefund,
		SourceID:   ev.RefundID,
		Status:     AdjustmentStatusPending,
	}
	inserted, err := s.repo.InsertAdjustmentIfAbsent(ctx, adj, now)
	if err != nil {
		return err
	}
	if !inserted {
		return nil
	}
	if tx == nil {
		tx = db.TxFrom(ctx)
	}
	if tx == nil {
		return nil
	}
	return audit.Record(ctx, tx, systemActor().event("merchant", bill.MerchantID, "billing_adjustment.created", "billing_adjustment", adj.ID, nil, adjustmentSnapshot(adj)))
}

// ---- 代理收益账本 ----

// resolveAgentForMerchantWithInfo 解析商户当前归属代理：优先有效绑定（merchant_agent_binding），
// 否则回退 merchant.agent_id；并要求代理 active 且在城市有生效授权（agent_city）。
func (s *Service) resolveAgentForMerchantWithInfo(ctx context.Context, info *MerchantInfo, cityID string, now time.Time) (string, error) {
	if info == nil {
		return "", nil
	}
	bound, err := s.repo.GetActiveAgentBinding(ctx, info.ID, now)
	if err != nil {
		return "", err
	}
	agentID := bound
	if agentID == "" && info.AgentID != nil {
		agentID = strings.TrimSpace(*info.AgentID)
	}
	if agentID == "" {
		return "", nil
	}
	ok, err := s.repo.AgentCoversCity(ctx, agentID, cityID, now)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", nil
	}
	return agentID, nil
}

// accrueForBill 在账单标记已支付后按 ratio_bp × 净实收（payable_fen）记提代理收益（accrual，pending）。
// 仅当 agent_revenue.enabled=true、商户归属有效代理且当前费率 ratio_bp>0 时生成；幂等。
func (s *Service) accrueForBill(ctx context.Context, tx *gorm.DB, b *ServiceDayBill, now time.Time) error {
	if b == nil || b.PayableFen <= 0 {
		return nil
	}
	if !s.flagEnabled(ctx, featureflag.AgentRevenueEnabled, featureflag.Scope{CityID: b.CityID, MerchantID: b.MerchantID}) {
		return nil
	}
	info, err := s.repo.GetMerchantInfo(ctx, b.MerchantID)
	if err != nil {
		return err
	}
	if info == nil {
		return nil
	}
	agentID, err := s.resolveAgentForMerchantWithInfo(ctx, info, b.CityID, now)
	if err != nil {
		return err
	}
	if agentID == "" {
		return nil
	}
	platformID := info.PlatformID
	if platformID == "" {
		platformID, err = s.repo.FirstPlatformID(ctx)
		if err != nil {
			return err
		}
	}
	ratio := 0
	tariffVersion := b.TariffVersion
	if platformID != "" {
		t, err := s.repo.GetTariffByVersion(ctx, platformID, b.FeeType, b.TariffVersion)
		if err != nil {
			return err
		}
		if t == nil {
			t, err = s.repo.GetActiveTariff(ctx, platformID, b.FeeType, now)
			if err != nil {
				return err
			}
		}
		if t != nil {
			ratio = t.RatioBp
			tariffVersion = t.Version
		}
	}
	if ratio <= 0 {
		return nil
	}
	amount := ComputeAgentShare(b.PayableFen, ratio)
	if amount == 0 {
		return nil
	}
	snap := RuleSnapshot{
		Kind:          "accrual",
		FeeType:       b.FeeType,
		TariffVersion: tariffVersion,
		RatioBp:       ratio,
		BaseAmountFen: b.PayableFen,
		BillID:        b.ID,
		BillNo:        b.BillNo,
		BusinessDay:   b.BusinessDay.Format("2006-01-02"),
		AgentID:       agentID,
		CityID:        b.CityID,
		MerchantID:    b.MerchantID,
		ComputedAt:    now,
		RoundMode:     "floor",
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	bd := b.BusinessDay
	billID := b.ID
	entry := &AgentRevenueLedger{
		ID:               idgen.New(),
		AgentID:          agentID,
		CityID:           b.CityID,
		MerchantID:       b.MerchantID,
		BillID:           &billID,
		RuleSnapshotJSON: raw,
		BaseAmountFen:    b.PayableFen,
		Type:             LedgerTypeAccrual,
		Status:           LedgerStatusPending,
		AmountFen:        amount,
		SourceType:       LedgerSourceServiceDayBill,
		SourceID:         b.ID,
		BusinessDay:      &bd,
	}
	inserted, err := s.repo.InsertLedgerIfAbsent(ctx, entry, now)
	if err != nil {
		return err
	}
	if !inserted {
		return nil
	}
	entry.CreatedAt = now
	entry.UpdatedAt = now
	return audit.Record(ctx, tx, systemActor().event("merchant", b.MerchantID, "agent_revenue.accrued", "agent_revenue_ledger", entry.ID, nil, ledgerAuditSnapshot(entry, &snap)))
}

// recordLedgerAdjustment 在已支付账单的调整单生效后，按既有 accrual 快照的比例记调整类账本条目
// （type=adjustment, source=billing_adjustment）；仅当存在对应 accrual 且开关开启时生成。
func (s *Service) recordLedgerAdjustment(ctx context.Context, tx *gorm.DB, b *ServiceDayBill, adj *BillingAdjustment, actor Actor, now time.Time) error {
	if b == nil || adj == nil || adj.AmountFen == 0 {
		return nil
	}
	if !s.flagEnabled(ctx, featureflag.AgentRevenueEnabled, featureflag.Scope{CityID: b.CityID, MerchantID: b.MerchantID}) {
		return nil
	}
	accrual, err := s.repo.GetLedgerByBill(ctx, b.ID, LedgerTypeAccrual)
	if err != nil {
		return err
	}
	if accrual == nil {
		return nil
	}
	var base RuleSnapshot
	if len(accrual.RuleSnapshotJSON) > 0 {
		_ = json.Unmarshal(accrual.RuleSnapshotJSON, &base)
	}
	ratio := base.RatioBp
	if ratio <= 0 {
		return nil
	}
	amount := ComputeAgentShare(adj.AmountFen, ratio)
	if amount == 0 {
		return nil
	}
	snap := RuleSnapshot{
		Kind:          "adjustment",
		FeeType:       b.FeeType,
		TariffVersion: base.TariffVersion,
		RatioBp:       ratio,
		BaseAmountFen: adj.AmountFen,
		BillID:        b.ID,
		BillNo:        b.BillNo,
		AdjustmentID:  adj.ID,
		BusinessDay:   b.BusinessDay.Format("2006-01-02"),
		AgentID:       accrual.AgentID,
		CityID:        b.CityID,
		MerchantID:    b.MerchantID,
		ComputedAt:    now,
		RoundMode:     "floor",
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	bd := b.BusinessDay
	billID := b.ID
	entry := &AgentRevenueLedger{
		ID:               idgen.New(),
		AgentID:          accrual.AgentID,
		CityID:           b.CityID,
		MerchantID:       b.MerchantID,
		BillID:           &billID,
		RuleSnapshotJSON: raw,
		BaseAmountFen:    adj.AmountFen,
		Type:             LedgerTypeAdjustment,
		Status:           LedgerStatusPending,
		AmountFen:        amount,
		SourceType:       LedgerSourceBillingAdjustment,
		SourceID:         adj.ID,
		BusinessDay:      &bd,
	}
	inserted, err := s.repo.InsertLedgerIfAbsent(ctx, entry, now)
	if err != nil {
		return err
	}
	if !inserted {
		return nil
	}
	entry.CreatedAt = now
	entry.UpdatedAt = now
	return audit.Record(ctx, tx, actor.event("merchant", b.MerchantID, "agent_revenue.adjusted", "agent_revenue_ledger", entry.ID, nil, ledgerAuditSnapshot(entry, &snap)))
}

// SettlementRequestInput 是代理提交结算登记的入参。
type SettlementRequestInput struct {
	AgentID    string
	CityID     string
	MerchantID string
	AmountFen  int
	Note       string
}

// CreateSettlementRequest 代理登记结算申请：生成 type=settlement、status=pending 的账本条目，
// 由平台后续确认（confirm）并结算（settle）。
func (s *Service) CreateSettlementRequest(ctx context.Context, actor Actor, in SettlementRequestInput) (*AgentRevenueLedger, error) {
	if in.AgentID == "" {
		return nil, apperr.Forbidden("没有操作权限")
	}
	if in.CityID == "" {
		return nil, apperr.Validation("城市 ID 不能为空")
	}
	if in.MerchantID == "" {
		return nil, apperr.Validation("商户 ID 不能为空")
	}
	if in.AmountFen == 0 {
		return nil, apperr.Validation("结算金额不能为 0")
	}
	note := strings.TrimSpace(in.Note)
	if len([]rune(note)) > MaxReasonRunes {
		return nil, apperr.Validation("备注不能超过 500 个字符")
	}
	if s.flags != nil && !s.flags.Enabled(ctx, featureflag.Scope{CityID: in.CityID, MerchantID: in.MerchantID}, featureflag.AgentRevenueEnabled) {
		return nil, apperr.FeatureDisabled(featureflag.AgentRevenueEnabled, "代理收益功能未启用")
	}
	merchant, err := s.repo.GetMerchantInfo(ctx, in.MerchantID)
	if err != nil {
		return nil, mapErr(err, "")
	}
	if merchant == nil {
		return nil, apperr.NotFound("商户不存在")
	}
	if merchant.CityID != in.CityID {
		return nil, apperr.Validation("商户不属于该城市")
	}
	now := s.now()
	entryID := idgen.New()
	snap := RuleSnapshot{
		Kind:        "settlement_request",
		AgentID:     in.AgentID,
		CityID:      in.CityID,
		MerchantID:  in.MerchantID,
		AmountFen:   in.AmountFen,
		RequestedBy: actor.UserID,
		ComputedAt:  now,
		Note:        note,
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		return nil, mapErr(err, "")
	}
	var notePtr *string
	if note != "" {
		n := note
		notePtr = &n
	}
	entry := &AgentRevenueLedger{
		ID:               entryID,
		AgentID:          in.AgentID,
		CityID:           in.CityID,
		MerchantID:       in.MerchantID,
		RuleSnapshotJSON: raw,
		BaseAmountFen:    0,
		Type:             LedgerTypeSettlement,
		Status:           LedgerStatusPending,
		AmountFen:        in.AmountFen,
		SourceType:       LedgerSourceSettlementRequest,
		SourceID:         entryID,
		Note:             notePtr,
	}
	err = db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		txCtx := db.TxContext(ctx, tx)
		inserted, err := s.repo.InsertLedgerIfAbsent(txCtx, entry, now)
		if err != nil {
			return err
		}
		if !inserted {
			return apperr.Conflict("结算登记已存在")
		}
		return audit.Record(txCtx, tx, actor.event("merchant", in.MerchantID, "agent_revenue.settlement_requested", "agent_revenue_ledger", entry.ID, nil, ledgerAuditSnapshot(entry, &snap)))
	})
	if err != nil {
		return nil, mapErr(err, "结算登记已存在")
	}
	entry.CreatedAt = now
	entry.UpdatedAt = now
	return entry, nil
}

// ConfirmLedgerEntry 确认账本条目：pending → confirmed；已确认幂等返回。
func (s *Service) ConfirmLedgerEntry(ctx context.Context, actor Actor, entryID string) (*AgentRevenueLedger, error) {
	now := s.now()
	var out *AgentRevenueLedger
	err := db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		txCtx := db.TxContext(ctx, tx)
		l, err := s.repo.GetLedgerByIDForUpdate(txCtx, entryID)
		if err != nil {
			return err
		}
		if l == nil {
			return apperr.NotFound("账本条目不存在")
		}
		if l.Status == LedgerStatusConfirmed {
			out = l
			return nil
		}
		if !CanTransitionLedger(l.Status, LedgerStatusConfirmed) {
			return apperr.InvalidStateTransition(l.Status, LedgerStatusConfirmed, "账本条目当前状态不允许确认")
		}
		before := ledgerSnapshot(l)
		if err := s.repo.UpdateLedgerFields(txCtx, l.ID, map[string]any{
			"status": LedgerStatusConfirmed, "confirmed_at": now, "updated_at": now,
		}); err != nil {
			return err
		}
		l.Status = LedgerStatusConfirmed
		l.ConfirmedAt = &now
		l.UpdatedAt = now
		out = l
		return audit.Record(txCtx, tx, actor.event("merchant", l.MerchantID, "agent_revenue.confirmed", "agent_revenue_ledger", l.ID, before, ledgerSnapshot(l)))
	})
	if err != nil {
		return nil, mapErr(err, "账本条目状态冲突")
	}
	return out, nil
}

// SettleLedgerEntry 标记已结算：confirmed → settled；已结算幂等返回。
func (s *Service) SettleLedgerEntry(ctx context.Context, actor Actor, entryID string) (*AgentRevenueLedger, error) {
	now := s.now()
	var out *AgentRevenueLedger
	err := db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		txCtx := db.TxContext(ctx, tx)
		l, err := s.repo.GetLedgerByIDForUpdate(txCtx, entryID)
		if err != nil {
			return err
		}
		if l == nil {
			return apperr.NotFound("账本条目不存在")
		}
		if l.Status == LedgerStatusSettled {
			out = l
			return nil
		}
		if !CanTransitionLedger(l.Status, LedgerStatusSettled) {
			return apperr.InvalidStateTransition(l.Status, LedgerStatusSettled, "账本条目当前状态不允许结算")
		}
		before := ledgerSnapshot(l)
		if err := s.repo.UpdateLedgerFields(txCtx, l.ID, map[string]any{
			"status": LedgerStatusSettled, "settled_at": now, "updated_at": now,
		}); err != nil {
			return err
		}
		l.Status = LedgerStatusSettled
		l.SettledAt = &now
		l.UpdatedAt = now
		out = l
		return audit.Record(txCtx, tx, actor.event("merchant", l.MerchantID, "agent_revenue.settled", "agent_revenue_ledger", l.ID, before, ledgerSnapshot(l)))
	})
	if err != nil {
		return nil, mapErr(err, "账本条目状态冲突")
	}
	return out, nil
}

// ReverseLedgerEntry 冲正账本条目：pending/confirmed → reversed（已结算不可冲正）；已冲正幂等返回。
// OpenAPI 未暴露独立冲正接口，作为内部服务能力供差错处理与测试使用。
func (s *Service) ReverseLedgerEntry(ctx context.Context, actor Actor, entryID, reason string) (*AgentRevenueLedger, error) {
	now := s.now()
	var out *AgentRevenueLedger
	err := db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		txCtx := db.TxContext(ctx, tx)
		l, err := s.repo.GetLedgerByIDForUpdate(txCtx, entryID)
		if err != nil {
			return err
		}
		if l == nil {
			return apperr.NotFound("账本条目不存在")
		}
		if l.Status == LedgerStatusReversed {
			out = l
			return nil
		}
		if !CanTransitionLedger(l.Status, LedgerStatusReversed) {
			return apperr.InvalidStateTransition(l.Status, LedgerStatusReversed, "账本条目当前状态不允许冲正")
		}
		before := ledgerSnapshot(l)
		fields := map[string]any{"status": LedgerStatusReversed, "updated_at": now}
		clean := strings.TrimSpace(reason)
		if clean != "" {
			if len([]rune(clean)) > MaxReasonRunes {
				return apperr.Validation("冲正原因不能超过 500 个字符")
			}
			fields["note"] = clean
			l.Note = &clean
		}
		if err := s.repo.UpdateLedgerFields(txCtx, l.ID, fields); err != nil {
			return err
		}
		l.Status = LedgerStatusReversed
		l.UpdatedAt = now
		out = l
		return audit.Record(txCtx, tx, actor.event("merchant", l.MerchantID, "agent_revenue.reversed", "agent_revenue_ledger", l.ID, before, ledgerSnapshot(l)))
	})
	if err != nil {
		return nil, mapErr(err, "账本条目状态冲突")
	}
	return out, nil
}

// ListLedger 分页查询代理收益账本。
func (s *Service) ListLedger(ctx context.Context, f LedgerFilter, offset, limit int) ([]AgentRevenueLedger, int64, error) {
	rows, total, err := s.repo.ListLedger(ctx, f, offset, limit)
	if err != nil {
		return nil, 0, mapErr(err, "")
	}
	return rows, total, nil
}

// ---- 审计快照 ----

func tariffSnapshot(t *TariffVersion) map[string]any {
	if t == nil {
		return nil
	}
	return map[string]any{
		"id":             t.ID,
		"platform_id":    t.PlatformID,
		"fee_type":       t.FeeType,
		"version":        t.Version,
		"amount_fen":     t.AmountFen,
		"ratio_bp":       t.RatioBp,
		"effective_from": t.EffectiveFrom.UTC().Format(time.RFC3339),
		"effective_to":   formatTimePtr(t.EffectiveTo),
		"status":         t.Status,
	}
}

func billSnapshot(b *ServiceDayBill) map[string]any {
	if b == nil {
		return nil
	}
	return map[string]any{
		"id":             b.ID,
		"bill_no":        b.BillNo,
		"merchant_id":    b.MerchantID,
		"city_id":        b.CityID,
		"business_day":   b.BusinessDay.Format("2006-01-02"),
		"fee_type":       b.FeeType,
		"tariff_version": b.TariffVersion,
		"amount_fen":     b.AmountFen,
		"adjustment_fen": b.AdjustmentFen,
		"payable_fen":    b.PayableFen,
		"status":         b.Status,
	}
}

func adjustmentSnapshot(a *BillingAdjustment) map[string]any {
	if a == nil {
		return nil
	}
	return map[string]any{
		"id":          a.ID,
		"bill_id":     a.BillID,
		"type":        a.Type,
		"amount_fen":  a.AmountFen,
		"reason":      a.Reason,
		"source_type": a.SourceType,
		"source_id":   a.SourceID,
		"status":      a.Status,
	}
}

func ledgerSnapshot(l *AgentRevenueLedger) map[string]any {
	if l == nil {
		return nil
	}
	return map[string]any{
		"id":              l.ID,
		"agent_id":        l.AgentID,
		"city_id":         l.CityID,
		"merchant_id":     l.MerchantID,
		"type":            l.Type,
		"status":          l.Status,
		"base_amount_fen": l.BaseAmountFen,
		"amount_fen":      l.AmountFen,
		"source_type":     l.SourceType,
		"source_id":       l.SourceID,
	}
}

func ledgerAuditSnapshot(l *AgentRevenueLedger, snap *RuleSnapshot) map[string]any {
	out := ledgerSnapshot(l)
	if snap != nil {
		out["rule_snapshot"] = snap
	}
	return out
}

func formatTimePtr(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
