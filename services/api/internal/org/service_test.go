package org

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
)

func assertAppErr(t *testing.T, err error, code string, status int, msgContains string) {
	t.Helper()
	if err == nil {
		t.Fatalf("期望错误 %s，但得到 nil", code)
	}
	var e *apperr.E
	if !errors.As(err, &e) {
		t.Fatalf("期望 *apperr.E，得到 %T: %v", err, err)
	}
	if e.Code != code {
		t.Fatalf("错误码期望 %s，得到 %s（%s）", code, e.Code, e.Message)
	}
	if e.HTTPStatus != status {
		t.Fatalf("HTTP 状态期望 %d，得到 %d", status, e.HTTPStatus)
	}
	if msgContains != "" && !strings.Contains(e.Message, msgContains) {
		t.Fatalf("错误消息期望包含 %q，得到 %q", msgContains, e.Message)
	}
}

func fieldMessages(t *testing.T, e *apperr.E) map[string]string {
	t.Helper()
	out := map[string]string{}
	if e == nil || e.Details == nil {
		return out
	}
	raw, err := json.Marshal(e.Details["fields"])
	if err != nil {
		t.Fatalf("details.fields 无法序列化: %v", err)
	}
	var fields []struct {
		Field   string `json:"field"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatalf("details.fields 类型不符: %s", string(raw))
	}
	for _, f := range fields {
		out[f.Field] = f.Message
	}
	return out
}

func TestValidationErrDetails(t *testing.T) {
	if e := validationErr("坏参数", nil); e == nil || e.Details != nil {
		t.Fatalf("无字段时不应附带 details: %#v", e)
	}
	e := validationErr("坏参数", map[string]string{"name": "必填"})
	if e.Code != apperr.CodeValidationFailed || e.HTTPStatus != 400 {
		t.Fatalf("错误码/状态不符: %+v", e)
	}
	fields := fieldMessages(t, e)
	if fields["name"] != "必填" {
		t.Fatalf("字段明细不符: %#v", fields)
	}
}

func TestBlankToNilAndStrPtr(t *testing.T) {
	if blankToNil(nil) != nil {
		t.Fatal("nil 应返回 nil")
	}
	blank := "   "
	if blankToNil(&blank) != nil {
		t.Fatal("空白字符串应归一为 nil")
	}
	v := "  abc  "
	got := blankToNil(&v)
	if got == nil || *got != "abc" {
		t.Fatalf("应去除首尾空白，得到 %v", got)
	}
	if s := strPtr("x"); s == nil || *s != "x" {
		t.Fatal("strPtr 结果不符")
	}
}

func TestValidateTimezone(t *testing.T) {
	cases := []struct {
		name    string
		tz      string
		wantErr string
	}{
		{"空", "   ", "时区不能为空"},
		{"过长", strings.Repeat("a", 65), "时区长度不能超过 64 个字符"},
		{"Local 拒绝", "Local", "时区必须为 IANA 时区名称"},
		{"非法", "Mars/Olympus", "时区必须为合法的 IANA 时区名称"},
		{"合法上海", "Asia/Shanghai", ""},
		{"合法 UTC", "UTC", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := validateTimezone(tc.tz)
			if tc.wantErr == "" {
				if e != nil {
					t.Fatalf("期望通过，得到 %v", e)
				}
				return
			}
			if e == nil || !strings.Contains(e.Message, tc.wantErr) {
				t.Fatalf("期望错误包含 %q，得到 %v", tc.wantErr, e)
			}
			if e.HTTPStatus != 400 || e.Code != apperr.CodeValidationFailed {
				t.Fatalf("应为 400 VALIDATION_FAILED: %+v", e)
			}
		})
	}
}

func TestValidateCityInput(t *testing.T) {
	active := "active"
	ok, e := validateCityInput(CityInput{Code: "  CITY001 ", Name: " 杭州 ", Timezone: " Asia/Shanghai ", Status: &active})
	if e != nil {
		t.Fatalf("合法输入应通过: %v", e)
	}
	if ok.Code != "CITY001" || ok.Name != "杭州" || ok.Timezone != "Asia/Shanghai" || ok.Status == nil || *ok.Status != "active" {
		t.Fatalf("归一化结果不符: %+v", ok)
	}

	_, e = validateCityInput(CityInput{Code: "", Name: "", Timezone: ""})
	if e == nil {
		t.Fatal("空 code/name 应失败")
	}
	fields := fieldMessages(t, e)
	if fields["code"] != "必填" || fields["name"] != "必填" {
		t.Fatalf("字段明细不符: %#v", fields)
	}

	_, e = validateCityInput(CityInput{Code: "bad code!", Name: "城市", Timezone: "Asia/Shanghai"})
	if e == nil || fieldMessages(t, e)["code"] == "" {
		t.Fatalf("非法 code 应失败: %v", e)
	}
	_, e = validateCityInput(CityInput{Code: strings.Repeat("A", 33), Name: "城市", Timezone: "Asia/Shanghai"})
	if e == nil || fieldMessages(t, e)["code"] == "" {
		t.Fatalf("超长 code 应失败: %v", e)
	}
	_, e = validateCityInput(CityInput{Code: "CITY1", Name: strings.Repeat("城", 129), Timezone: "Asia/Shanghai"})
	if e == nil || fieldMessages(t, e)["name"] == "" {
		t.Fatalf("超长 name 应失败: %v", e)
	}
	// code/name 校验失败时不应提前校验时区（返回字段级错误）。
	_, e = validateCityInput(CityInput{Code: "", Name: "", Timezone: "Bad/Zone"})
	if e == nil || fieldMessages(t, e)["code"] == "" {
		t.Fatalf("应优先返回 code/name 错误: %v", e)
	}
	// code/name 合法时校验时区。
	_, e = validateCityInput(CityInput{Code: "CITY1", Name: "城市", Timezone: "Bad/Zone"})
	if e == nil || !strings.Contains(e.Message, "IANA") {
		t.Fatalf("非法时区应失败: %v", e)
	}
	bad := "deleted"
	_, e = validateCityInput(CityInput{Code: "CITY1", Name: "城市", Timezone: "Asia/Shanghai", Status: &bad})
	if e == nil || fieldMessages(t, e)["status"] == "" {
		t.Fatalf("非法 status 应失败: %v", e)
	}
}

func TestValidateMerchantCommon(t *testing.T) {
	empty := "  "
	name, cat, desc, addr, phone, lat, lng, fields := validateMerchantCommon("  夜宵店 ", &empty, nil, nil, nil, nil, nil)
	if len(fields) != 0 {
		t.Fatalf("合法输入不应有字段错误: %#v", fields)
	}
	if name != "夜宵店" || cat != nil || desc != nil || addr != nil || phone != nil || lat != nil || lng != nil {
		t.Fatalf("归一化结果不符: %q %v %v %v %v", name, cat, desc, addr, phone)
	}

	_, _, _, _, _, _, _, fields = validateMerchantCommon("", nil, nil, nil, nil, nil, nil)
	if fields["name"] == "" {
		t.Fatalf("空 name 应失败: %#v", fields)
	}
	long := strings.Repeat("a", 130)
	catLong := strings.Repeat("c", 65)
	descLong := strings.Repeat("d", 513)
	addrLong := strings.Repeat("e", 256)
	phoneLong := strings.Repeat("1", 33)
	badLat := 90.1
	badLng := -180.1
	_, _, _, _, _, _, _, fields = validateMerchantCommon(long, &catLong, &descLong, &addrLong, &phoneLong, &badLat, &badLng)
	for _, k := range []string{"name", "category", "description", "address", "phone", "lat", "lng"} {
		if fields[k] == "" {
			t.Fatalf("字段 %s 应有校验错误: %#v", k, fields)
		}
	}
	edgeLat := -90.0
	edgeLng := 180.0
	_, _, _, _, _, _, _, fields = validateMerchantCommon("边界", nil, nil, nil, nil, &edgeLat, &edgeLng)
	if len(fields) != 0 {
		t.Fatalf("边界经纬度应合法: %#v", fields)
	}
}

func TestStatusHelpers(t *testing.T) {
	if !validMerchantStatus(StatusOnboarding) || !validMerchantStatus(StatusActive) || !validMerchantStatus(StatusSuspended) || !validMerchantStatus(StatusClosed) {
		t.Fatal("已知商户状态应合法")
	}
	if validMerchantStatus(StatusEnded) || validMerchantStatus("") {
		t.Fatal("非法商户状态不应通过")
	}
	if !validAgentStatus(StatusActive) || !validAgentStatus(StatusSuspended) || !validAgentStatus(StatusTerminated) {
		t.Fatal("已知代理状态应合法")
	}
	if validAgentStatus(StatusClosed) || validAgentStatus("x") {
		t.Fatal("非法代理状态不应通过")
	}
	if !validPilotScope("city") || !validPilotScope("merchant") || !validPilotScope("user") {
		t.Fatal("已知白名单范围应合法")
	}
	if validPilotScope(ScopePlatform) || validPilotScope("") {
		t.Fatal("非法白名单范围不应通过")
	}
}

func TestMapFlagScope(t *testing.T) {
	scopeType, scopeID, e := mapFlagScope("global", "")
	if e != nil || scopeType != ScopePlatform || scopeID != "" {
		t.Fatalf("global 应映射为 platform: %q %q %v", scopeType, scopeID, e)
	}
	scopeType, scopeID, e = mapFlagScope(" platform ", " ")
	if e != nil || scopeType != ScopePlatform || scopeID != "" {
		t.Fatalf("platform 别名应映射为 platform: %q %q %v", scopeType, scopeID, e)
	}
	scopeType, scopeID, e = mapFlagScope("city", "01CITY")
	if e != nil || scopeType != "city" || scopeID != "01CITY" {
		t.Fatalf("city 范围不符: %q %q %v", scopeType, scopeID, e)
	}
	scopeType, scopeID, e = mapFlagScope("merchant", "01MERCH")
	if e != nil || scopeType != "merchant" || scopeID != "01MERCH" {
		t.Fatalf("merchant 范围不符: %q %q %v", scopeType, scopeID, e)
	}

	_, _, e = mapFlagScope("global", "x")
	assertAppErr(t, e, apperr.CodeValidationFailed, 400, "global 范围不允许指定 scope_id")
	_, _, e = mapFlagScope("city", "")
	assertAppErr(t, e, apperr.CodeValidationFailed, 400, "必须指定 scope_id")
	_, _, e = mapFlagScope("merchant", "   ")
	assertAppErr(t, e, apperr.CodeValidationFailed, 400, "必须指定 scope_id")
	_, _, e = mapFlagScope("city", strings.Repeat("x", 27))
	assertAppErr(t, e, apperr.CodeValidationFailed, 400, "scope_id")
	_, _, e = mapFlagScope("user", "x")
	assertAppErr(t, e, apperr.CodeValidationFailed, 400, "不支持的开关范围类型")
}

func TestFlagSnapshotRoundTrip(t *testing.T) {
	f := &FeatureFlag{
		Enabled:       true,
		Killed:        false,
		ConfigJSON:    []byte(`{"limit":10,"mode":"soft"}`),
		ConfigVersion: 3,
	}
	st := flagSnapshot(f)
	if !st.Enabled || st.Killed || st.Version != 3 || st.ConfigJSON["mode"] != "soft" {
		t.Fatalf("快照不符: %+v", st)
	}
	// nil / 非法 JSON 时配置归一为空 map
	empty := flagSnapshot(&FeatureFlag{})
	if empty.ConfigJSON == nil || len(empty.ConfigJSON) != 0 {
		t.Fatalf("空配置应归一为空 map: %+v", empty)
	}
	if bad := flagSnapshot(&FeatureFlag{ConfigJSON: []byte("not-json")}); bad.ConfigJSON == nil || len(bad.ConfigJSON) != 0 {
		t.Fatalf("非法配置应归一为空 map: %+v", bad)
	}
}

func TestSnapshotToFlagState(t *testing.T) {
	if _, ok := snapshotToFlagState(nil); ok {
		t.Fatal("空快照应返回 false")
	}
	if _, ok := snapshotToFlagState([]byte("")); ok {
		t.Fatal("零长快照应返回 false")
	}
	if _, ok := snapshotToFlagState([]byte("{bad")); ok {
		t.Fatal("非法 JSON 应返回 false")
	}
	st, ok := snapshotToFlagState([]byte(`{"enabled":true,"killed":true,"config_json":{"a":1},"version":5}`))
	if !ok || !st.Enabled || !st.Killed || st.Version != 5 || st.ConfigJSON["a"] != float64(1) {
		t.Fatalf("快照解析不符: %+v ok=%v", st, ok)
	}
	st, ok = snapshotToFlagState([]byte(`{"enabled":false,"killed":false,"config_json":null,"version":1}`))
	if !ok || st.ConfigJSON == nil {
		t.Fatalf("config_json=null 时应归一为空 map: %+v ok=%v", st, ok)
	}
}

func TestPageOffsetLimit(t *testing.T) {
	p := Page{Page: 3, PageSize: 20}
	if p.Offset() != 40 || p.Limit() != 20 {
		t.Fatalf("分页计算错误: offset=%d limit=%d", p.Offset(), p.Limit())
	}
	if (Page{Page: 1, PageSize: 1}).Offset() != 0 {
		t.Fatal("首页 offset 应为 0")
	}
}

func TestActorEvent(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	a := Actor{ID: "01ACTOR", Role: RolePlatformAdmin, RequestID: "req-1", IP: "10.0.0.1"}
	ev := a.event(ScopePlatform, "", "city.create", "city", "01CITY", nil, map[string]any{"code": "CITY001"})
	if ev.ActorID != "01ACTOR" || ev.ActorRole != RolePlatformAdmin || ev.RequestID != "req-1" || ev.IP != "10.0.0.1" {
		t.Fatalf("事件字段不符: %+v", ev)
	}
	if ev.ScopeType != ScopePlatform || ev.Action != "city.create" || ev.TargetType != "city" || ev.TargetID != "01CITY" {
		t.Fatalf("事件范围/目标不符: %+v", ev)
	}
	_ = now
}

func TestDTOConversions(t *testing.T) {
	if got := apiScopeFromDB(ScopePlatform); got != "global" {
		t.Fatalf("platform 应映射为 global，得到 %q", got)
	}
	if got := apiScopeFromDB("city"); got != "city" {
		t.Fatalf("city 应原样返回，得到 %q", got)
	}

	ts := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	c := CityDTO(City{ID: "01CITY", Code: "CITY001", Name: "示例城市", Timezone: "Asia/Shanghai", Status: StatusActive, CreatedAt: ts, UpdatedAt: ts})
	if c.Id != "01CITY" || c.Code != "CITY001" || c.Timezone != "Asia/Shanghai" || c.Status != "active" || c.CreatedAt == nil || !c.CreatedAt.Equal(ts) {
		t.Fatalf("CityDTO 不符: %+v", c)
	}
	if rows := CityListDTO(nil); rows == nil || len(rows) != 0 {
		t.Fatal("CityListDTO(nil) 应返回非 nil 空切片")
	}
	if rows := MerchantListDTO(nil); rows == nil || len(rows) != 0 {
		t.Fatal("MerchantListDTO(nil) 应返回非 nil 空切片")
	}
	if rows := AgentListDTO(nil); rows == nil || len(rows) != 0 {
		t.Fatal("AgentListDTO(nil) 应返回非 nil 空切片")
	}
	if rows := FeatureFlagListDTO(nil); rows == nil || len(rows) != 0 {
		t.Fatal("FeatureFlagListDTO(nil) 应返回非 nil 空切片")
	}
	if rows := FeatureFlagHistoryListDTO(nil); rows == nil || len(rows) != 0 {
		t.Fatal("FeatureFlagHistoryListDTO(nil) 应返回非 nil 空切片")
	}
	if rows := PilotWhitelistListDTO(nil); rows == nil || len(rows) != 0 {
		t.Fatal("PilotWhitelistListDTO(nil) 应返回非 nil 空切片")
	}
	if rows := AuditLogListDTO(nil); rows == nil || len(rows) != 0 {
		t.Fatal("AuditLogListDTO(nil) 应返回非 nil 空切片")
	}

	pub := MerchantPublicDTO(Merchant{ID: "01M", CityID: "01C", Name: "商户", Status: StatusActive, OwnerUserID: strPtr("01U"), AgentID: strPtr("01A")})
	if pub.Id != "01M" || pub.Name != "商户" || pub.CityId == nil || *pub.CityId != "01C" {
		t.Fatalf("MerchantPublicDTO 不符: %+v", pub)
	}

	flag := FeatureFlagDTO(FeatureFlag{
		ID:            "01F",
		ScopeType:     ScopePlatform,
		ScopeID:       "",
		FeatureKey:    "billing.saas_fee",
		Enabled:       true,
		ConfigJSON:    []byte(`{"ratio_bp":660}`),
		ConfigVersion: 2,
		UpdatedBy:     strPtr("01U"),
		CreatedAt:     ts,
		UpdatedAt:     ts,
	})
	if flag.Id != "01F" || string(flag.ScopeType) != "global" || flag.ScopeId != nil || flag.Version != 2 || flag.ValueJson == nil || (*flag.ValueJson)["ratio_bp"] != float64(660) {
		t.Fatalf("FeatureFlagDTO 不符: %+v", flag)
	}
	scoped := FeatureFlagDTO(FeatureFlag{ID: "01F2", ScopeType: "city", ScopeID: "01CITY", FeatureKey: "city_agent.enabled", Enabled: false, ConfigVersion: 1})
	if string(scoped.ScopeType) != "city" || scoped.ScopeId == nil || *scoped.ScopeId != "01CITY" || scoped.ValueJson != nil {
		t.Fatalf("城市范围 FeatureFlagDTO 不符: %+v", scoped)
	}

	w := PilotWhitelistEntryDTO(PilotWhitelist{ID: "01W", ScopeType: "merchant", ScopeID: "01M", Status: StatusActive, Enabled: true, Note: strPtr("试点"), CreatedAt: ts, UpdatedAt: ts})
	if w.Id != "01W" || w.ScopeId != "01M" || w.Note == nil || *w.Note != "试点" {
		t.Fatalf("PilotWhitelistEntryDTO 不符: %+v", w)
	}

	al := AuditLogDTO(AuditLogRow{ID: "01L", ActorID: strPtr("01U"), ActorType: "user", ActorRole: strPtr(RolePlatformAdmin), ScopeType: strPtr(ScopePlatform), ScopeID: strPtr(""), Action: "city.create", TargetType: strPtr("city"), TargetID: strPtr("01C"), RequestID: strPtr("req"), IP: strPtr("10.0.0.1"), CreatedAt: ts, UpdatedAt: ts})
	if al.Id != "01L" || al.Action != "city.create" || al.TargetId == nil || *al.TargetId != "01C" || al.ActorId != "01U" || al.ScopeType == nil || *al.ScopeType != ScopePlatform {
		t.Fatalf("AuditLogDTO 不符: %+v", al)
	}
}
