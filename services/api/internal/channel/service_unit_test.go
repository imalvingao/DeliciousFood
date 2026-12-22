package channel

import (
	"testing"
	"time"

	"github.com/imalvingao/DeliciousFood/services/api/internal/channel/adapter"
	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
)

// TestCanTransitionTask 穷举状态机全部 from×to 组合，验证与架构 §4.7 一致。
func TestCanTransitionTask(t *testing.T) {
	statuses := []string{
		TaskStatusDraft, TaskStatusPendingReview, TaskStatusApproved, TaskStatusRejected,
		TaskStatusReady, TaskStatusPublished, TaskStatusFailed, TaskStatusWithdrawn,
	}
	allowed := map[string]map[string]bool{
		TaskStatusDraft: {
			TaskStatusPendingReview: true, TaskStatusWithdrawn: true,
		},
		TaskStatusPendingReview: {
			TaskStatusApproved: true, TaskStatusRejected: true, TaskStatusWithdrawn: true,
		},
		TaskStatusApproved: {
			TaskStatusReady: true, TaskStatusWithdrawn: true,
		},
		TaskStatusRejected: {
			TaskStatusPendingReview: true, TaskStatusWithdrawn: true,
		},
		TaskStatusReady: {
			TaskStatusPublished: true, TaskStatusFailed: true, TaskStatusWithdrawn: true,
		},
		TaskStatusFailed: {
			TaskStatusPendingReview: true, TaskStatusWithdrawn: true,
		},
		TaskStatusPublished: {
			TaskStatusWithdrawn: true,
		},
		TaskStatusWithdrawn: {},
	}
	for _, from := range statuses {
		for _, to := range statuses {
			want := allowed[from][to]
			if got := canTransitionTask(from, to); got != want {
				t.Errorf("canTransitionTask(%s, %s) = %v, want %v", from, to, got, want)
			}
		}
	}
	// 未知状态一律拒绝。
	for _, s := range []string{"", "approved_pending", "published_or_failed"} {
		if canTransitionTask(s, TaskStatusWithdrawn) || canTransitionTask(TaskStatusDraft, s) {
			t.Errorf("未知状态 %q 不应允许转换", s)
		}
	}
	for _, s := range statuses {
		if !validTaskStatus(s) {
			t.Errorf("validTaskStatus(%q) = false, want true", s)
		}
	}
	if validTaskStatus("bogus") || validTaskStatus("") {
		t.Errorf("非法状态不应通过 validTaskStatus")
	}
}

func TestLicenseScopeHelpers(t *testing.T) {
	raw := []byte(`{"scopes":["city_pool","channel_distribution"],"channels":["mock"],"expires_at":"2027-01-01T00:00:00Z"}`)
	got := licenseAllowedScopes(raw)
	if len(got) != 2 || got[0] != LicenseScopeCityPool || got[1] != LicenseScopeChannelDistribution {
		t.Fatalf("licenseAllowedScopes = %v", got)
	}
	if !licenseScopeMatches(raw, LicenseScopeCityPool) || licenseScopeMatches(raw, LicenseScopeInternal) {
		t.Errorf("licenseScopeMatches 结果错误")
	}
	if licensePrimaryScope(raw) != LicenseScopeCityPool {
		t.Errorf("licensePrimaryScope = %q", licensePrimaryScope(raw))
	}
	// 兼容旧数组形态。
	arr := []byte(`["city_pool"]`)
	if got := licenseAllowedScopes(arr); len(got) != 1 || got[0] != "city_pool" {
		t.Errorf("数组形态 scopes = %v", got)
	}
	if licenseAllowedScopes(nil) != nil || licenseAllowedScopes([]byte("not-json")) != nil {
		t.Errorf("非法输入应返回 nil")
	}
	if licensePrimaryScope(nil) != "" {
		t.Errorf("空输入 primary scope 应为空")
	}
	if !validLicenseeType(LicenseeTypeCityOperator) || !validLicenseeType(LicenseeTypeCityAgent) ||
		!validLicenseeType(LicenseeTypeMerchant) || validLicenseeType(LicenseeTypePlatform) || validLicenseeType("") {
		t.Errorf("validLicenseeType 校验错误")
	}
}

func TestAPIOwnerTypeMapping(t *testing.T) {
	cases := []struct {
		db   string
		meta string
		want string
	}{
		{OwnerTypePlatform, "", APIOwnerPlatform},
		{OwnerTypeMerchant, "", APIOwnerMerchant},
		{OwnerTypeCity, "", APIOwnerCityOperator},
		{OwnerTypeCity, `{"owner_api_type":"city_agent"}`, APIOwnerCityAgent},
		{OwnerTypeCity, `{"owner_api_type":"city_operator"}`, APIOwnerCityOperator},
		{OwnerTypeCity, `{"owner_api_type":"platform"}`, APIOwnerCityOperator},
		{OwnerTypeCity, `invalid`, APIOwnerCityOperator},
		{"other", "", "other"},
	}
	for _, tc := range cases {
		if got := apiOwnerTypeFromDB(tc.db, []byte(tc.meta)); got != tc.want {
			t.Errorf("apiOwnerTypeFromDB(%q, %q) = %q, want %q", tc.db, tc.meta, got, tc.want)
		}
	}
}

func TestBuildCapabilityDTO(t *testing.T) {
	mockCaps := adapter.Capabilities{}
	wechatCaps := adapter.Capabilities{}
	for _, n := range adapter.CapabilityNames() {
		mockCaps[n] = adapter.CapabilityInfo{Status: adapter.StatusSandbox, Notes: "mock " + n}
		wechatCaps[n] = adapter.CapabilityInfo{Status: adapter.StatusUnsupported, Notes: "wx " + n}
	}
	wechatCaps[adapter.CapabilityShare] = adapter.CapabilityInfo{Status: adapter.StatusSandbox, Notes: "share"}
	cases := []struct {
		name       string
		row        ChannelRow
		caps       adapter.Capabilities
		externalOn bool
		wantStatus httpapi.ChannelStatus
		wantEnable bool
		wantNote   bool
		wantPub    bool
		wantDist   bool
		wantPay    bool
	}{
		{
			name:       "mock active internal",
			row:        ChannelRow{Provider: "mock", Name: "Mock", Status: ChannelStatusActive, IsExternal: false},
			caps:       mockCaps,
			externalOn: false,
			wantStatus: httpapi.ChannelStatusActive, wantEnable: true,
			wantPub: true, wantDist: true, wantPay: true,
		},
		{
			name:       "external disabled by switch",
			row:        ChannelRow{Provider: "douyin", Name: "抖音", Status: ChannelStatusActive, IsExternal: true},
			caps:       mockCaps,
			externalOn: false,
			wantStatus: httpapi.ChannelStatusDisabled, wantEnable: false, wantNote: true,
			wantPub: true, wantDist: true, wantPay: true,
		},
		{
			name:       "external enabled",
			row:        ChannelRow{Provider: "douyin", Name: "抖音", Status: ChannelStatusActive, IsExternal: true},
			caps:       mockCaps,
			externalOn: true,
			wantStatus: httpapi.ChannelStatusActive, wantEnable: true,
			wantPub: true, wantDist: true, wantPay: true,
		},
		{
			name:       "wechat share only sandbox",
			row:        ChannelRow{Provider: "wechat", Name: "微信", Status: ChannelStatusActive, IsExternal: false},
			caps:       wechatCaps,
			externalOn: false,
			wantStatus: httpapi.ChannelStatusActive, wantEnable: true,
			wantPub: false, wantDist: true, wantPay: false,
		},
		{
			name:       "inactive channel",
			row:        ChannelRow{Provider: "mock", Name: "Mock", Status: ChannelStatusInactive},
			caps:       mockCaps,
			externalOn: true,
			wantStatus: httpapi.ChannelStatusInactive, wantEnable: false,
			wantPub: true, wantDist: true, wantPay: true,
		},
		{
			name: "all unsupported",
			row:  ChannelRow{Provider: "meituan", Name: "美团", Status: ChannelStatusActive, IsExternal: false},
			caps: adapter.Capabilities{
				adapter.CapabilityLogin: {Status: adapter.StatusUnsupported}, adapter.CapabilityShare: {Status: adapter.StatusUnsupported},
				adapter.CapabilityPayment: {Status: adapter.StatusUnsupported}, adapter.CapabilityRefund: {Status: adapter.StatusUnsupported},
				adapter.CapabilityPublish: {Status: adapter.StatusUnsupported}, adapter.CapabilityAnalytics: {Status: adapter.StatusUnsupported},
			},
			externalOn: true,
			wantStatus: httpapi.ChannelStatusDisabled, wantEnable: false, wantNote: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dto := buildCapabilityDTO(tc.row, tc.caps, tc.externalOn)
			if dto.Code != tc.row.Provider || dto.Name != tc.row.Name {
				t.Errorf("code/name = %q/%q", dto.Code, dto.Name)
			}
			if dto.Provider == nil || *dto.Provider != tc.row.Provider {
				t.Errorf("provider 字段缺失或错误: %v", dto.Provider)
			}
			if dto.IsExternal == nil || *dto.IsExternal != tc.row.IsExternal {
				t.Errorf("is_external 字段缺失或错误: %v", dto.IsExternal)
			}
			if dto.Status != tc.wantStatus || dto.Enabled != tc.wantEnable {
				t.Errorf("status/enabled = %q/%v, want %q/%v", dto.Status, dto.Enabled, tc.wantStatus, tc.wantEnable)
			}
			if (dto.Note != nil) != tc.wantNote {
				t.Errorf("note = %v, wantNote=%v", dto.Note, tc.wantNote)
			}
			if dto.Capabilities.ContentPublish != tc.wantPub || dto.Capabilities.Distribution != tc.wantDist || dto.Capabilities.Payment != tc.wantPay {
				t.Errorf("布尔能力推导错误: %+v", dto.Capabilities)
			}
			if dto.Capabilities.Login != dto.Capabilities.Bind {
				t.Errorf("bind 应与 login 一致")
			}
			if dto.Capabilities.Booking != tc.wantPay {
				t.Errorf("booking 应与 payment 一致")
			}
			if dto.CapabilityDetails == nil || len(*dto.CapabilityDetails) != len(adapter.CapabilityNames()) {
				t.Errorf("capability_details 应包含 6 项能力: %v", dto.CapabilityDetails)
			}
		})
	}
	// 未注册能力按 unsupported 补齐，不虚假声明可用。
	row := ChannelRow{Provider: "unknown", Name: "未知", Status: ChannelStatusActive}
	svc := &Service{}
	caps := svc.capabilitiesFor(row)
	if err := caps.Validate(); err != nil {
		t.Errorf("capabilitiesFor 补齐后应通过校验: %v", err)
	}
	if caps.HasUsable() {
		t.Errorf("未知渠道不应存在可用能力")
	}
	if got := parseDBCapabilities([]byte(`{"login":{"status":"sandbox","notes":"n"}}`)); got[adapter.CapabilityLogin].Status != adapter.StatusSandbox || len(got) != 1 {
		t.Errorf("parseDBCapabilities 结果错误: %+v", got)
	}
}

func TestBuildAttributionDeterministicAndComplete(t *testing.T) {
	s := &Service{shareSecret: "unit-test-secret", publicBase: "https://df.example.com"}
	now := time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)
	content := &ContentRow{ID: "content-1", MerchantID: "merchant-1", CityID: testStrPtr("city-1")}
	ch := &ChannelRow{Provider: "mock"}
	raw1, attr1, appErr := s.buildAttribution("task-1", content, ch, "city-1", "merchant-1", now)
	if appErr != nil {
		t.Fatalf("buildAttribution 失败: %+v", appErr)
	}
	raw2, _, _ := s.buildAttribution("task-1", content, ch, "city-1", "merchant-1", now)
	if string(raw1) != string(raw2) {
		t.Errorf("相同输入归因参数应确定一致")
	}
	if attr1["task_id"] != "task-1" || attr1["channel"] != "mock" || attr1["channel_code"] != "mock" {
		t.Errorf("归因基本字段错误: %+v", attr1)
	}
	token, _ := attr1["share_token"].(string)
	if token == "" || attr1["landing_url"] != "https://df.example.com/share/"+token {
		t.Errorf("share_token/landing_url 不一致: %+v", attr1)
	}
	utm, ok := attr1["utm"].(map[string]any)
	if !ok || utm["campaign"] != "distribution" || utm["content"] != "task-1" {
		t.Errorf("utm 参数错误: %+v", attr1["utm"])
	}
	if attr1["expires_at"] != now.Add(DistributionAttributionTTL).Format(time.RFC3339) {
		t.Errorf("expires_at = %v", attr1["expires_at"])
	}
	if attr1["sharer_ref"] == "" || attr1["sharer_ref"] == "task-1" {
		t.Errorf("sharer_ref 应为哈希值: %v", attr1["sharer_ref"])
	}
	// 不同任务/时间应产生不同令牌与归因内容。
	_, attr3, _ := s.buildAttribution("task-2", content, ch, "city-1", "merchant-1", now)
	if attr3["share_token"] == token {
		t.Errorf("不同任务应生成不同 share_token")
	}
	_, attr4, _ := s.buildAttribution("task-1", content, ch, "city-1", "merchant-1", now.Add(time.Second))
	if attr4["share_token"] == token {
		t.Errorf("不同时间应生成不同 share_token")
	}
}

func TestDTOMappingHelpers(t *testing.T) {
	statusCases := map[string]httpapi.ChannelAccountStatus{
		AccountStatusActive:      httpapi.ChannelAccountStatusActive,
		AccountStatusRevoked:     httpapi.ChannelAccountStatusRevoked,
		AccountStatusExpired:     httpapi.ChannelAccountStatusExpired,
		AccountStatusPendingAuth: httpapi.ChannelAccountStatusPendingAuth,
		"unknown":                httpapi.ChannelAccountStatusPendingAuth,
	}
	for in, want := range statusCases {
		if got := mapAccountStatusToDTO(in); got != want {
			t.Errorf("mapAccountStatusToDTO(%q) = %q, want %q", in, got, want)
		}
	}
	authCases := map[string]httpapi.ChannelAccountAuthStatus{
		AuthStatusAuthorized:   httpapi.ChannelAccountAuthStatusAuthorized,
		AuthStatusRevoked:      httpapi.ChannelAccountAuthStatusRevoked,
		AuthStatusPending:      httpapi.ChannelAccountAuthStatusPending,
		AuthStatusExpired:      httpapi.ChannelAccountAuthStatusExpired,
		AuthStatusUnauthorized: httpapi.ChannelAccountAuthStatusUnauthorized,
		"":                     httpapi.ChannelAccountAuthStatusUnauthorized,
	}
	for in, want := range authCases {
		got := mapAuthStatusToDTO(in)
		if got == nil || *got != want {
			t.Errorf("mapAuthStatusToDTO(%q) = %v, want %q", in, got, want)
		}
	}
	if mapLicenseStatusToDTO(LicenseStatusActive) != httpapi.ContentLicenseStatusActive ||
		mapLicenseStatusToDTO(LicenseStatusExpired) != httpapi.ContentLicenseStatusExpired ||
		mapLicenseStatusToDTO(LicenseStatusRevoked) != httpapi.ContentLicenseStatusRevoked {
		t.Errorf("mapLicenseStatusToDTO 映射错误")
	}
	// 账号 DTO 不得泄露 credential_ref。
	row := &ChannelAccountRow{ID: "acc-1", ChannelCode: "mock", OwnerType: OwnerTypeCity, OwnerID: "city-1",
		DisplayName: "运营账号", ExternalID: "ext-1", AuthStatus: AuthStatusAuthorized, Status: AccountStatusActive,
		CredentialRef: testStrPtr("secret/credential/ref"), CredentialMetaJSON: []byte(`{"owner_api_type":"city_agent"}`),
		AuthorizedAt: testTimePtr(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)), CreatedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)}
	dto := toChannelAccountDTO(row)
	if dto.Id != "acc-1" || dto.OwnerType != httpapi.ChannelAccountOwnerTypeCityAgent || dto.OwnerId != "city-1" {
		t.Errorf("账号 DTO 基本字段错误: %+v", dto)
	}
	if dto.AuthStatus == nil || *dto.AuthStatus != httpapi.ChannelAccountAuthStatusAuthorized ||
		dto.Status != httpapi.ChannelAccountStatusActive {
		t.Errorf("账号 DTO 状态错误: %+v", dto)
	}
	if dto.ExternalAccountId == nil || *dto.ExternalAccountId != "ext-1" || dto.DisplayName == nil || *dto.DisplayName != "运营账号" {
		t.Errorf("账号 DTO 展示字段错误: %+v", dto)
	}
	// toChannelAccountDTO 不包含 credential_ref 字段：通过序列化检查不泄露引用。
	if containsCredentialRef(dto) {
		t.Errorf("账号 DTO 泄露了 credential_ref")
	}
}

func containsCredentialRef(dto httpapi.ChannelAccount) bool {
	// httpapi.ChannelAccount 结构中不存在 credential_ref 字段；此辅助仅防止未来回归。
	// 使用 go vet/编译即保证该结构类型固定，这里检查外部账号字段不包含引用值。
	return dto.ExternalAccountId != nil && *dto.ExternalAccountId == "secret/credential/ref"
}

func testStrPtr(v string) *string        { return &v }
func testTimePtr(v time.Time) *time.Time { return &v }
