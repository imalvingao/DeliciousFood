package billing

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
)

func TestParseCityTimezone(t *testing.T) {
	cases := []struct {
		name string
		tz   string
		want string
	}{
		{"shanghai", "Asia/Shanghai", "Asia/Shanghai"},
		{"new_york", "America/New_York", "America/New_York"},
		{"empty_fallback", "", DefaultCityTimezone},
		{"blank_fallback", "   ", DefaultCityTimezone},
		{"invalid_fallback", "Not/AZone", DefaultCityTimezone},
		{"utc", "UTC", "UTC"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			loc := ParseCityTimezone(tc.tz)
			if loc == nil {
				t.Fatalf("ParseCityTimezone(%q) returned nil", tc.tz)
			}
			if loc.String() != tc.want {
				t.Fatalf("ParseCityTimezone(%q) = %q, want %q", tc.tz, loc.String(), tc.want)
			}
		})
	}
}

func TestIsSettlementDue(t *testing.T) {
	shanghai := ParseCityTimezone("Asia/Shanghai")
	newYork := ParseCityTimezone("America/New_York")

	cases := []struct {
		name string
		now  time.Time
		loc  *time.Location
		want bool
	}{
		// 2026-12-21 16:09 UTC = 2026-12-22 00:09 Asia/Shanghai -> 未到 00:10
		{"shanghai_before_cutoff", time.Date(2026, 12, 21, 16, 9, 0, 0, time.UTC), shanghai, false},
		// 2026-12-21 16:10 UTC = 2026-12-22 00:10 Asia/Shanghai -> 到点
		{"shanghai_at_cutoff", time.Date(2026, 12, 21, 16, 10, 0, 0, time.UTC), shanghai, true},
		// 2026-12-21 16:00 UTC = 2026-12-22 00:00 Asia/Shanghai -> 未到
		{"shanghai_midnight", time.Date(2026, 12, 21, 16, 0, 0, 0, time.UTC), shanghai, false},
		// 2026-12-22 05:09 UTC = 2026-12-22 00:09 America/New_York (UTC-5) -> 未到
		{"newyork_before_cutoff", time.Date(2026, 12, 22, 5, 9, 0, 0, time.UTC), newYork, false},
		// 2026-12-22 05:10 UTC = 2026-12-22 00:10 America/New_York -> 到点
		{"newyork_at_cutoff", time.Date(2026, 12, 22, 5, 10, 0, 0, time.UTC), newYork, true},
		{"nil_loc_fallback", time.Date(2026, 12, 21, 16, 10, 0, 0, time.UTC), nil, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsSettlementDue(tc.now, tc.loc); got != tc.want {
				t.Fatalf("IsSettlementDue(%s, %v) = %v, want %v", tc.now.Format(time.RFC3339), tc.loc, got, tc.want)
			}
		})
	}
}

func TestSettlementTargetDay(t *testing.T) {
	shanghai := ParseCityTimezone("Asia/Shanghai")
	newYork := ParseCityTimezone("America/New_York")

	cases := []struct {
		name string
		now  time.Time
		loc  *time.Location
		want string
	}{
		// 2026-12-21 16:10 UTC = 2026-12-22 00:10 Asia/Shanghai -> 结算 2026-12-21
		{"shanghai_after_midnight", time.Date(2026, 12, 21, 16, 10, 0, 0, time.UTC), shanghai, "2026-12-21"},
		// 2026-12-21 15:59 UTC = 2026-12-21 23:59 Asia/Shanghai -> 仍返回前一日（调用方先判 due）
		{"shanghai_before_midnight", time.Date(2026, 12, 21, 15, 59, 0, 0, time.UTC), shanghai, "2026-12-20"},
		// 2026-12-22 05:10 UTC = 2026-12-22 00:10 America/New_York -> 结算 2026-12-21
		{"newyork_after_midnight", time.Date(2026, 12, 22, 5, 10, 0, 0, time.UTC), newYork, "2026-12-21"},
		// 跨月：2027-01-01 00:10 Asia/Shanghai -> 结算 2026-12-31
		{"shanghai_month_rollover", time.Date(2026, 12, 31, 16, 10, 0, 0, time.UTC), shanghai, "2026-12-31"},
		// 跨年：2027-01-01 16:10 Asia/Shanghai -> 结算 2027-01-01
		{"shanghai_new_year", time.Date(2027, 1, 1, 16, 10, 0, 0, time.UTC), shanghai, "2027-01-01"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := SettlementTargetDay(tc.now, tc.loc); got != tc.want {
				t.Fatalf("SettlementTargetDay(%s, %v) = %q, want %q", tc.now.Format(time.RFC3339), tc.loc, got, tc.want)
			}
		})
	}
}

func TestComputeBillNo(t *testing.T) {
	got := ComputeBillNo("m_123", "2026-12-21")
	want := "SDF-20261221-m_123"
	if got != want {
		t.Fatalf("ComputeBillNo = %q, want %q", got, want)
	}
	if len(got) > 64 {
		t.Fatalf("bill no length %d > 64", len(got))
	}
	// 同一输入确定性一致
	if ComputeBillNo("m_123", "2026-12-21") != got {
		t.Fatal("ComputeBillNo not deterministic")
	}
}

func TestComputeAgentShare(t *testing.T) {
	cases := []struct {
		name  string
		base  int
		ratio int
		want  int
	}{
		{"zero_base", 0, 500, 0},
		{"zero_ratio", 660, 0, 0},
		{"negative_ratio", 660, -100, 0},
		{"ten_percent_660", 660, 1000, 66},
		{"fifty_percent_660", 660, 5000, 330},
		{"hundred_percent_cap", 660, 10000, 660},
		{"ratio_over_10000_clamped", 660, 15000, 660},
		{"truncation_down", 999, 333, 33}, // 999*333/10000 = 33.2667
		{"negative_base_truncates_toward_zero", -660, 1000, -66},
		{"refund_partial_ratio", -330, 5000, -165},
		{"basis_point_one", 10000, 1, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ComputeAgentShare(tc.base, tc.ratio); got != tc.want {
				t.Fatalf("ComputeAgentShare(%d, %d) = %d, want %d", tc.base, tc.ratio, got, tc.want)
			}
		})
	}
}

func TestCanTransitionBill(t *testing.T) {
	allowed := [][2]string{
		{BillStatusPending, BillStatusConfirmed},
		{BillStatusPending, BillStatusWaived},
		{BillStatusPending, BillStatusCancelled},
		{BillStatusConfirmed, BillStatusPaid},
		{BillStatusConfirmed, BillStatusWaived},
		{BillStatusConfirmed, BillStatusInvoiced},
		{BillStatusConfirmed, BillStatusCancelled},
		{BillStatusInvoiced, BillStatusPaid},
		{BillStatusInvoiced, BillStatusCancelled},
	}
	for _, tr := range allowed {
		if !CanTransitionBill(tr[0], tr[1]) {
			t.Errorf("CanTransitionBill(%s, %s) = false, want true", tr[0], tr[1])
		}
	}
	denied := [][2]string{
		{BillStatusPending, BillStatusPaid},
		{BillStatusPending, BillStatusInvoiced},
		{BillStatusConfirmed, BillStatusPending},
		{BillStatusInvoiced, BillStatusWaived},
		{BillStatusPaid, BillStatusWaived},
		{BillStatusWaived, BillStatusPaid},
		{BillStatusCancelled, BillStatusConfirmed},
		{BillStatusPaid, BillStatusCancelled},
	}
	for _, tr := range denied {
		if CanTransitionBill(tr[0], tr[1]) {
			t.Errorf("CanTransitionBill(%s, %s) = true, want false", tr[0], tr[1])
		}
	}
}

func TestCanTransitionLedger(t *testing.T) {
	allowed := [][2]string{
		{LedgerStatusPending, LedgerStatusConfirmed},
		{LedgerStatusPending, LedgerStatusReversed},
		{LedgerStatusConfirmed, LedgerStatusSettled},
		{LedgerStatusConfirmed, LedgerStatusReversed},
	}
	for _, tr := range allowed {
		if !CanTransitionLedger(tr[0], tr[1]) {
			t.Errorf("CanTransitionLedger(%s, %s) = false, want true", tr[0], tr[1])
		}
	}
	denied := [][2]string{
		{LedgerStatusPending, LedgerStatusSettled},
		{LedgerStatusConfirmed, LedgerStatusPending},
		{LedgerStatusSettled, LedgerStatusReversed},
		{LedgerStatusReversed, LedgerStatusConfirmed},
		{LedgerStatusSettled, LedgerStatusPending},
	}
	for _, tr := range denied {
		if CanTransitionLedger(tr[0], tr[1]) {
			t.Errorf("CanTransitionLedger(%s, %s) = true, want false", tr[0], tr[1])
		}
	}
}

func TestCanTransitionAdjustment(t *testing.T) {
	if !CanTransitionAdjustment(AdjustmentStatusPending, AdjustmentStatusApproved) {
		t.Error("pending->approved should be allowed")
	}
	if !CanTransitionAdjustment(AdjustmentStatusPending, AdjustmentStatusRejected) {
		t.Error("pending->rejected should be allowed")
	}
	if CanTransitionAdjustment(AdjustmentStatusApproved, AdjustmentStatusRejected) {
		t.Error("approved->rejected should be denied")
	}
	if CanTransitionAdjustment(AdjustmentStatusRejected, AdjustmentStatusApproved) {
		t.Error("rejected->approved should be denied")
	}
	if CanTransitionAdjustment(AdjustmentStatusApproved, AdjustmentStatusApproved) {
		t.Error("approved->approved should be denied")
	}
}

func TestNormalizeReason(t *testing.T) {
	if got, ok := normalizeReason("  refund reason  "); !ok || got != "refund reason" {
		t.Fatalf("normalizeReason trim = (%q, %v)", got, ok)
	}
	if _, ok := normalizeReason("   "); ok {
		t.Error("blank reason should be rejected")
	}
	if _, ok := normalizeReason(""); ok {
		t.Error("empty reason should be rejected")
	}
	// 500 个汉字应通过（按字符而非字节计）
	maxRunes := strings.Repeat("理", MaxReasonRunes)
	if got, ok := normalizeReason(maxRunes); !ok || got != maxRunes {
		t.Fatalf("normalizeReason(%d runes) should pass", MaxReasonRunes)
	}
	tooLong := strings.Repeat("理", MaxReasonRunes+1)
	if _, ok := normalizeReason(tooLong); ok {
		t.Error("501 runes should be rejected")
	}
}

func TestRuleSnapshotJSONRoundTrip(t *testing.T) {
	now := time.Date(2026, 12, 22, 0, 10, 0, 0, time.UTC)
	snap := RuleSnapshot{
		Kind:          "accrual",
		FeeType:       FeeTypeSaasDayFee,
		TariffVersion: 1,
		RatioBp:       5000,
		BaseAmountFen: 660,
		BillID:        "bill_1",
		BillNo:        "SDF-20261221-m1",
		BusinessDay:   "2026-12-21",
		AgentID:       "agent_1",
		CityID:        "city_1",
		MerchantID:    "m1",
		AmountFen:     330,
		ComputedAt:    now,
		RoundMode:     "floor",
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	ledger := &AgentRevenueLedger{RuleSnapshotJSON: raw}
	got := snapshotFromLedger(ledger)
	if got.Kind != snap.Kind || got.RatioBp != snap.RatioBp || got.AmountFen != snap.AmountFen || got.BillID != snap.BillID {
		t.Fatalf("snapshot round trip mismatch: %+v", got)
	}
	if got.ComputedAt.UTC() != now {
		t.Fatalf("computed_at mismatch: %v", got.ComputedAt)
	}
	// 空/非法 JSON 返回零值且不 panic
	if snap := snapshotFromLedger(nil); snap.Kind != "" {
		t.Fatalf("nil ledger snapshot = %+v", snap)
	}
	if snap := snapshotFromLedger(&AgentRevenueLedger{RuleSnapshotJSON: []byte("{bad")}); snap.Kind != "" {
		t.Fatalf("invalid json snapshot = %+v", snap)
	}
}

func TestLedgerStatusFromAPI(t *testing.T) {
	cases := []struct {
		in     string
		want   string
		wantOK bool
	}{
		{"", "", true},
		{"pending", LedgerStatusPending, true},
		{"confirmed", LedgerStatusConfirmed, true},
		{"settled", LedgerStatusSettled, true},
		{"void", LedgerStatusReversed, true},
		{"reversed", LedgerStatusReversed, true},
		{"bogus", "", false},
	}
	for _, tc := range cases {
		got, ok := LedgerStatusFromAPI(tc.in)
		if ok != tc.wantOK || got != tc.want {
			t.Errorf("LedgerStatusFromAPI(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.want, tc.wantOK)
		}
	}
}

func TestDTOConversions(t *testing.T) {
	now := time.Date(2026, 12, 22, 1, 2, 3, 0, time.UTC)
	conf := now.Add(-time.Hour)
	waivedAt := now.Add(-time.Minute)
	reason := "试点免收"

	b := ServiceDayBill{
		ID:            "bill_1",
		BillNo:        "SDF-20261221-m1",
		MerchantID:    "m1",
		CityID:        "c1",
		BusinessDay:   now,
		FeeType:       FeeTypeSaasDayFee,
		TariffVersion: 1,
		AmountFen:     660,
		AdjustmentFen: 0,
		PayableFen:    660,
		Status:        BillStatusInvoiced,
		ConfirmedAt:   &conf,
		WaivedAt:      &waivedAt,
		WaiveReason:   &reason,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	dto := ToServiceDayBill(b)
	if dto.Status != httpapi.ServiceDayBillStatusConfirmed {
		t.Errorf("invoiced should map to confirmed, got %s", dto.Status)
	}
	if dto.FeeType != httpapi.FeeType(FeeTypeSaasDayFee) {
		t.Errorf("fee_type = %s", dto.FeeType)
	}
	if dto.BusinessDay.Time.Format("2006-01-02") != "2026-12-22" {
		t.Errorf("business_day = %s", dto.BusinessDay.Time.Format("2006-01-02"))
	}
	if dto.BillNo == nil || *dto.BillNo != "SDF-20261221-m1" {
		t.Errorf("bill_no = %v", dto.BillNo)
	}

	b.Status = BillStatusCancelled
	if ToServiceDayBill(b).Status != httpapi.ServiceDayBillStatusWaived {
		t.Error("cancelled should map to waived")
	}
	b.Status = BillStatusPaid
	if ToServiceDayBill(b).Status != httpapi.ServiceDayBillStatusPaid {
		t.Error("paid should map to paid")
	}

	et := now
	tv := TariffVersion{
		ID:            "tv1",
		FeeType:       FeeTypeSaasDayFee,
		Version:       2,
		AmountFen:     DefaultSaaSDayFeeFen,
		RatioBp:       500,
		EffectiveFrom: now.Add(-time.Hour),
		EffectiveTo:   &et,
		Status:        TariffStatusActive,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	tvDTO := ToTariffVersion(tv)
	if tvDTO.Status != httpapi.TariffVersionStatusActive || tvDTO.AmountFen != 660 || tvDTO.RatioBp == nil || *tvDTO.RatioBp != 500 {
		t.Errorf("tariff dto mismatch: %+v", tvDTO)
	}
	if tvDTO.EffectiveTo == nil || !tvDTO.EffectiveTo.Equal(et) {
		t.Errorf("effective_to mismatch")
	}

	day := now
	l := AgentRevenueLedger{
		ID:               "lg1",
		AgentID:          "a1",
		CityID:           "c1",
		MerchantID:       "m1",
		RuleSnapshotJSON: []byte(`{"kind":"accrual"}`),
		BaseAmountFen:    660,
		Type:             LedgerTypeAccrual,
		Status:           LedgerStatusReversed,
		AmountFen:        330,
		SourceType:       LedgerSourceServiceDayBill,
		SourceID:         "bill_1",
		BusinessDay:      &day,
		Note:             &reason,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	lDTO := ToAgentRevenueLedgerEntry(l)
	if lDTO.SourceType == nil || *lDTO.SourceType != httpapi.SaasFeeShare {
		t.Errorf("accrual source_type mismatch: %v", lDTO.SourceType)
	}
	if lDTO.Status != httpapi.AgentRevenueLedgerEntryStatusVoid {
		t.Errorf("reversed should map to void, got %s", lDTO.Status)
	}
	if lDTO.BusinessDay == nil || lDTO.BusinessDay.Time.Format("2006-01-02") != "2026-12-22" {
		t.Errorf("ledger business_day mismatch")
	}

	l.Type = LedgerTypeAdjustment
	if st := ToAgentRevenueLedgerEntry(l).SourceType; st == nil || *st != httpapi.ManualAdjustment {
		t.Errorf("adjustment source_type mismatch: %v", st)
	}
	l.Type = LedgerTypeSettlement
	if st := ToAgentRevenueLedgerEntry(l).SourceType; st == nil || *st != httpapi.Settlement {
		t.Errorf("settlement source_type mismatch: %v", st)
	}
	l.Status = LedgerStatusSettled
	if ToAgentRevenueLedgerEntry(l).Status != httpapi.AgentRevenueLedgerEntryStatusSettled {
		t.Error("settled should map to settled")
	}
}
