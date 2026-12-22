package billing

import (
	"encoding/json"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
)

// ToServiceDayBill 将领域账单映射为 OpenAPI ServiceDayBill。
// 状态映射说明：DB 的 invoiced（已开票待付）在契约中无对应枚举，映射为 confirmed；
// cancelled（已取消/不收费）在契约中无对应枚举，映射为 waived。
func ToServiceDayBill(b ServiceDayBill) httpapi.ServiceDayBill {
	out := httpapi.ServiceDayBill{
		Id:            b.ID,
		BillNo:        ptrString(b.BillNo),
		MerchantId:    b.MerchantID,
		CityId:        ptrString(b.CityID),
		BusinessDay:   dateOnly(b.BusinessDay),
		FeeType:       httpapi.FeeType(b.FeeType),
		TariffVersion: ptrInt(b.TariffVersion),
		AmountFen:     b.AmountFen,
		AdjustmentFen: ptrInt(b.AdjustmentFen),
		PayableFen:    ptrInt(b.PayableFen),
		Status:        billStatusAPI(b.Status),
		ConfirmedAt:   b.ConfirmedAt,
		PaidAt:        b.PaidAt,
		WaivedAt:      b.WaivedAt,
		WaiveReason:   b.WaiveReason,
	}
	if !b.CreatedAt.IsZero() {
		t := b.CreatedAt
		out.CreatedAt = &t
	}
	if !b.UpdatedAt.IsZero() {
		t := b.UpdatedAt
		out.UpdatedAt = &t
	}
	return out
}

// ToTariffVersion 将领域费率版本映射为 OpenAPI TariffVersion。
func ToTariffVersion(t TariffVersion) httpapi.TariffVersion {
	out := httpapi.TariffVersion{
		Id:            t.ID,
		FeeType:       httpapi.FeeType(t.FeeType),
		Version:       t.Version,
		AmountFen:     t.AmountFen,
		RatioBp:       ptrInt(t.RatioBp),
		EffectiveFrom: ptrTime(t.EffectiveFrom),
		EffectiveTo:   nil,
		Status:        tariffStatusAPI(t.Status),
	}
	if t.EffectiveTo != nil {
		et := *t.EffectiveTo
		out.EffectiveTo = &et
	}
	if !t.CreatedAt.IsZero() {
		ct := t.CreatedAt
		out.CreatedAt = &ct
	}
	if !t.UpdatedAt.IsZero() {
		ut := t.UpdatedAt
		out.UpdatedAt = &ut
	}
	return out
}

// ToAgentRevenueLedgerEntry 将领域账本条目映射为 OpenAPI AgentRevenueLedgerEntry。
// 类型映射：accrual→saas_fee_share；adjustment→manual_adjustment；settlement→settlement。
// 状态映射：reversed→void。
func ToAgentRevenueLedgerEntry(l AgentRevenueLedger) httpapi.AgentRevenueLedgerEntry {
	sourceType := ledgerSourceTypeAPI(l.Type)
	status := ledgerStatusAPI(l.Status)
	out := httpapi.AgentRevenueLedgerEntry{
		Id:          l.ID,
		AgentId:     l.AgentID,
		CityId:      ptrString(l.CityID),
		MerchantId:  ptrString(l.MerchantID),
		SourceType:  &sourceType,
		SourceId:    ptrString(l.SourceID),
		AmountFen:   l.AmountFen,
		Status:      status,
		ConfirmedAt: l.ConfirmedAt,
		SettledAt:   l.SettledAt,
		Note:        l.Note,
	}
	if l.BusinessDay != nil {
		d := dateOnly(*l.BusinessDay)
		out.BusinessDay = &d
	}
	if !l.CreatedAt.IsZero() {
		t := l.CreatedAt
		out.CreatedAt = &t
	}
	if !l.UpdatedAt.IsZero() {
		t := l.UpdatedAt
		out.UpdatedAt = &t
	}
	return out
}

// LedgerStatusFromAPI 将 OpenAPI 账本状态过滤值（pending/confirmed/settled/void）映射为 DB 状态。
// 同时接受 DB 原生值 reversed 以兼容运维查询。
func LedgerStatusFromAPI(status string) (string, bool) {
	switch status {
	case "":
		return "", true
	case LedgerStatusPending:
		return LedgerStatusPending, true
	case LedgerStatusConfirmed:
		return LedgerStatusConfirmed, true
	case LedgerStatusSettled:
		return LedgerStatusSettled, true
	case "void", LedgerStatusReversed:
		return LedgerStatusReversed, true
	default:
		return "", false
	}
}

func billStatusAPI(status string) httpapi.ServiceDayBillStatus {
	switch status {
	case BillStatusPending:
		return httpapi.ServiceDayBillStatusPending
	case BillStatusConfirmed, BillStatusInvoiced:
		return httpapi.ServiceDayBillStatusConfirmed
	case BillStatusPaid:
		return httpapi.ServiceDayBillStatusPaid
	case BillStatusWaived, BillStatusCancelled:
		return httpapi.ServiceDayBillStatusWaived
	default:
		return httpapi.ServiceDayBillStatus(status)
	}
}

func tariffStatusAPI(status string) httpapi.TariffVersionStatus {
	switch status {
	case TariffStatusActive:
		return httpapi.TariffVersionStatusActive
	case TariffStatusDraft:
		return httpapi.TariffVersionStatusDraft
	case TariffStatusRetired:
		return httpapi.TariffVersionStatusRetired
	default:
		return httpapi.TariffVersionStatus(status)
	}
}

func ledgerSourceTypeAPI(typ string) httpapi.AgentRevenueLedgerEntrySourceType {
	switch typ {
	case LedgerTypeAccrual:
		return httpapi.SaasFeeShare
	case LedgerTypeAdjustment:
		return httpapi.ManualAdjustment
	case LedgerTypeSettlement:
		return httpapi.Settlement
	default:
		return httpapi.AgentRevenueLedgerEntrySourceType(typ)
	}
}

func ledgerStatusAPI(status string) httpapi.AgentRevenueLedgerEntryStatus {
	switch status {
	case LedgerStatusPending:
		return httpapi.AgentRevenueLedgerEntryStatusPending
	case LedgerStatusConfirmed:
		return httpapi.AgentRevenueLedgerEntryStatusConfirmed
	case LedgerStatusSettled:
		return httpapi.AgentRevenueLedgerEntryStatusSettled
	case LedgerStatusReversed:
		return httpapi.AgentRevenueLedgerEntryStatusVoid
	default:
		return httpapi.AgentRevenueLedgerEntryStatus(status)
	}
}

func dateOnly(t time.Time) openapi_types.Date {
	u := t.UTC()
	return openapi_types.Date{Time: time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC)}
}

func ptrString(v string) *string { return &v }

func ptrInt(v int) *int { return &v }

func ptrTime(v time.Time) *time.Time {
	if v.IsZero() {
		return nil
	}
	t := v
	return &t
}

// snapshotFromLedger 从账本条目解析规则快照（解析失败返回零值）。
func snapshotFromLedger(l *AgentRevenueLedger) RuleSnapshot {
	var snap RuleSnapshot
	if l == nil || len(l.RuleSnapshotJSON) == 0 {
		return snap
	}
	_ = json.Unmarshal(l.RuleSnapshotJSON, &snap)
	return snap
}
