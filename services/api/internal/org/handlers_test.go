package org

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
)

// orgStub 以嵌入 Service 接口的方式只覆盖测试用到的方法（未覆盖的方法被调用时 panic，便于发现意外调用）。
type orgStub struct {
	Service

	lastActor *Actor

	listActiveCities func(ctx context.Context) ([]City, error)
	createCity       func(ctx context.Context, actor Actor, in CityInput) (*City, error)
	updateCity       func(ctx context.Context, actor Actor, id string, in CityInput) (*City, error)
	listMerchants    func(ctx context.Context, f MerchantFilter, page Page) ([]Merchant, int64, error)
	getMerchant      func(ctx context.Context, id string) (*Merchant, error)
	getPublic        func(ctx context.Context, id string) (*Merchant, error)
	createMerchant   func(ctx context.Context, actor Actor, in MerchantInput) (*Merchant, error)
	updateMerchant   func(ctx context.Context, actor Actor, id string, p MerchantPatch) (*Merchant, error)
	bindAgent        func(ctx context.Context, actor Actor, merchantID, agentID, reason string) (*Merchant, error)
	transferCity     func(ctx context.Context, actor Actor, merchantID, cityID, reason string) (*Merchant, error)
	listAgents       func(ctx context.Context, page Page) ([]AgentView, int64, error)
	createAgent      func(ctx context.Context, actor Actor, in AgentInput) (*AgentView, error)
	updateAgent      func(ctx context.Context, actor Actor, id string, p AgentPatch) (*AgentView, error)
	grantAgentCity   func(ctx context.Context, actor Actor, agentID string, in AgentCityInput) (*AgentView, error)
	revokeAgentCity  func(ctx context.Context, actor Actor, agentID, cityID string) error
	listFlags        func(ctx context.Context, scopeType, scopeID *string) ([]FeatureFlag, error)
	putFlag          func(ctx context.Context, actor Actor, in FeatureFlagUpdate) (*FeatureFlag, error)
	listFlagHistory  func(ctx context.Context, f FlagHistoryFilter, page Page) ([]FeatureFlagHistory, int64, error)
	killFlag         func(ctx context.Context, actor Actor, key, reason string) (*FeatureFlag, error)
	rollbackFlag     func(ctx context.Context, actor Actor, id string, version int, reason string) (*FeatureFlag, error)
	listPilot        func(ctx context.Context, scopeType *string, page Page) ([]PilotWhitelist, int64, error)
	upsertPilot      func(ctx context.Context, actor Actor, in PilotWhitelistInput) (*PilotWhitelist, error)
	deletePilot      func(ctx context.Context, actor Actor, scopeType, scopeID string) error
	listAuditLogs    func(ctx context.Context, f AuditFilter, page Page) ([]AuditLogRow, int64, error)
}

func (s *orgStub) record(a Actor) { s.lastActor = &a }

func (s *orgStub) ListActiveCities(ctx context.Context) ([]City, error) {
	if s.listActiveCities != nil {
		return s.listActiveCities(ctx)
	}
	return []City{}, nil
}

func (s *orgStub) CreateCity(ctx context.Context, actor Actor, in CityInput) (*City, error) {
	s.record(actor)
	if s.createCity != nil {
		return s.createCity(ctx, actor, in)
	}
	return &City{ID: "01CITY", Code: in.Code, Name: in.Name, Timezone: in.Timezone, Status: "active"}, nil
}

func (s *orgStub) UpdateCity(ctx context.Context, actor Actor, id string, in CityInput) (*City, error) {
	s.record(actor)
	if s.updateCity != nil {
		return s.updateCity(ctx, actor, id, in)
	}
	return &City{ID: id, Code: in.Code, Name: in.Name, Timezone: in.Timezone, Status: "active"}, nil
}

func (s *orgStub) ListMerchants(ctx context.Context, f MerchantFilter, page Page) ([]Merchant, int64, error) {
	if s.listMerchants != nil {
		return s.listMerchants(ctx, f, page)
	}
	return []Merchant{}, 0, nil
}

func (s *orgStub) GetMerchant(ctx context.Context, id string) (*Merchant, error) {
	if s.getMerchant != nil {
		return s.getMerchant(ctx, id)
	}
	return &Merchant{ID: id, Name: "商户"}, nil
}

func (s *orgStub) GetPublicMerchant(ctx context.Context, id string) (*Merchant, error) {
	if s.getPublic != nil {
		return s.getPublic(ctx, id)
	}
	return &Merchant{ID: id, Name: "商户"}, nil
}

func (s *orgStub) CreateMerchant(ctx context.Context, actor Actor, in MerchantInput) (*Merchant, error) {
	s.record(actor)
	if s.createMerchant != nil {
		return s.createMerchant(ctx, actor, in)
	}
	return &Merchant{ID: "01MERCHANT", Name: in.Name, CityID: in.CityID, Status: "onboarding"}, nil
}

func (s *orgStub) UpdateMerchant(ctx context.Context, actor Actor, id string, p MerchantPatch) (*Merchant, error) {
	s.record(actor)
	if s.updateMerchant != nil {
		return s.updateMerchant(ctx, actor, id, p)
	}
	return &Merchant{ID: id, Name: p.Name, Status: "active"}, nil
}

func (s *orgStub) BindMerchantAgent(ctx context.Context, actor Actor, merchantID, agentID, reason string) (*Merchant, error) {
	s.record(actor)
	if s.bindAgent != nil {
		return s.bindAgent(ctx, actor, merchantID, agentID, reason)
	}
	return &Merchant{ID: merchantID, Name: "商户"}, nil
}

func (s *orgStub) TransferMerchantCity(ctx context.Context, actor Actor, merchantID, cityID, reason string) (*Merchant, error) {
	s.record(actor)
	if s.transferCity != nil {
		return s.transferCity(ctx, actor, merchantID, cityID, reason)
	}
	return &Merchant{ID: merchantID, CityID: cityID, Name: "商户"}, nil
}

func (s *orgStub) ListAgents(ctx context.Context, page Page) ([]AgentView, int64, error) {
	if s.listAgents != nil {
		return s.listAgents(ctx, page)
	}
	return []AgentView{}, 0, nil
}

func (s *orgStub) CreateAgent(ctx context.Context, actor Actor, in AgentInput) (*AgentView, error) {
	s.record(actor)
	if s.createAgent != nil {
		return s.createAgent(ctx, actor, in)
	}
	return &AgentView{Agent: Agent{ID: "01AGENT", Name: in.Name, Status: "active"}, CityIDs: []string{}}, nil
}

func (s *orgStub) UpdateAgent(ctx context.Context, actor Actor, id string, p AgentPatch) (*AgentView, error) {
	s.record(actor)
	if s.updateAgent != nil {
		return s.updateAgent(ctx, actor, id, p)
	}
	return &AgentView{Agent: Agent{ID: id, Name: p.Name, Status: "active"}, CityIDs: []string{}}, nil
}

func (s *orgStub) GrantAgentCity(ctx context.Context, actor Actor, agentID string, in AgentCityInput) (*AgentView, error) {
	s.record(actor)
	if s.grantAgentCity != nil {
		return s.grantAgentCity(ctx, actor, agentID, in)
	}
	return &AgentView{Agent: Agent{ID: agentID, Name: "代理", Status: "active"}, CityIDs: []string{in.CityID}}, nil
}

func (s *orgStub) RevokeAgentCity(ctx context.Context, actor Actor, agentID, cityID string) error {
	s.record(actor)
	if s.revokeAgentCity != nil {
		return s.revokeAgentCity(ctx, actor, agentID, cityID)
	}
	return nil
}

func (s *orgStub) ListFlags(ctx context.Context, scopeType, scopeID *string) ([]FeatureFlag, error) {
	if s.listFlags != nil {
		return s.listFlags(ctx, scopeType, scopeID)
	}
	return []FeatureFlag{}, nil
}

func (s *orgStub) PutFlag(ctx context.Context, actor Actor, in FeatureFlagUpdate) (*FeatureFlag, error) {
	s.record(actor)
	if s.putFlag != nil {
		return s.putFlag(ctx, actor, in)
	}
	return &FeatureFlag{ID: "01FLAG", ScopeType: ScopePlatform, FeatureKey: in.FeatureKey, Enabled: in.Enabled, ConfigVersion: 2}, nil
}

func (s *orgStub) ListFlagHistory(ctx context.Context, f FlagHistoryFilter, page Page) ([]FeatureFlagHistory, int64, error) {
	if s.listFlagHistory != nil {
		return s.listFlagHistory(ctx, f, page)
	}
	return []FeatureFlagHistory{}, 0, nil
}

func (s *orgStub) KillFlag(ctx context.Context, actor Actor, key, reason string) (*FeatureFlag, error) {
	s.record(actor)
	if s.killFlag != nil {
		return s.killFlag(ctx, actor, key, reason)
	}
	return &FeatureFlag{ID: "01FLAG", ScopeType: ScopePlatform, FeatureKey: key, Killed: true, ConfigVersion: 3}, nil
}

func (s *orgStub) RollbackFlag(ctx context.Context, actor Actor, id string, version int, reason string) (*FeatureFlag, error) {
	s.record(actor)
	if s.rollbackFlag != nil {
		return s.rollbackFlag(ctx, actor, id, version, reason)
	}
	return &FeatureFlag{ID: id, ScopeType: ScopePlatform, ConfigVersion: version + 1}, nil
}

func (s *orgStub) ListPilotWhitelist(ctx context.Context, scopeType *string, page Page) ([]PilotWhitelist, int64, error) {
	if s.listPilot != nil {
		return s.listPilot(ctx, scopeType, page)
	}
	return []PilotWhitelist{}, 0, nil
}

func (s *orgStub) UpsertPilotWhitelist(ctx context.Context, actor Actor, in PilotWhitelistInput) (*PilotWhitelist, error) {
	s.record(actor)
	if s.upsertPilot != nil {
		return s.upsertPilot(ctx, actor, in)
	}
	return &PilotWhitelist{ID: "01PILOT", ScopeType: in.ScopeType, ScopeID: in.ScopeID, Status: "active", Enabled: true, ExpiresAt: in.ExpiresAt, Note: in.Note}, nil
}

func (s *orgStub) DeletePilotWhitelist(ctx context.Context, actor Actor, scopeType, scopeID string) error {
	s.record(actor)
	if s.deletePilot != nil {
		return s.deletePilot(ctx, actor, scopeType, scopeID)
	}
	return nil
}

func (s *orgStub) ListAuditLogs(ctx context.Context, f AuditFilter, page Page) ([]AuditLogRow, int64, error) {
	if s.listAuditLogs != nil {
		return s.listAuditLogs(ctx, f, page)
	}
	return []AuditLogRow{}, 0, nil
}

func orgNewCtx(method, target, body string, sess *httpapi.Session) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	var r *http.Request
	if body != "" {
		r = httptest.NewRequest(method, target, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
	} else {
		r = httptest.NewRequest(method, target, nil)
	}
	r.Header.Set("X-Request-Id", "req-org-test")
	c.Request = r
	c.Set("multica.request_id", "req-org-test")
	if sess != nil {
		c.Set("multica.session", sess)
	}
	return c, w
}

type orgErrEnvelope struct {
	Error struct {
		Code      string          `json:"code"`
		Message   string          `json:"message"`
		RequestID string          `json:"request_id"`
		Details   json.RawMessage `json:"details"`
	} `json:"error"`
}

func orgWantError(t *testing.T, w *httptest.ResponseRecorder, status int, code, msgContains string) orgErrEnvelope {
	t.Helper()
	if w.Code != status {
		t.Fatalf("HTTP 状态 = %d，期望 %d；body=%s", w.Code, status, w.Body.String())
	}
	var env orgErrEnvelope
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("错误响应不是合法 JSON: %v；body=%s", err, w.Body.String())
	}
	if env.Error.Code != code {
		t.Fatalf("错误码 = %q，期望 %q", env.Error.Code, code)
	}
	if msgContains != "" && !strings.Contains(env.Error.Message, msgContains) {
		t.Fatalf("错误消息 = %q，期望包含 %q", env.Error.Message, msgContains)
	}
	if env.Error.RequestID != "req-org-test" {
		t.Fatalf("request_id = %q，期望 req-org-test", env.Error.RequestID)
	}
	return env
}

func orgDecode(t *testing.T, w *httptest.ResponseRecorder, dst any) {
	t.Helper()
	if err := json.Unmarshal(w.Body.Bytes(), dst); err != nil {
		t.Fatalf("响应不是合法 JSON: %v；body=%s", err, w.Body.String())
	}
}

var (
	orgAdminSess    = &httpapi.Session{UserID: "01ADMIN", Roles: []string{RolePlatformAdmin}, TokenID: "tok-admin"}
	orgCustomerSess = &httpapi.Session{UserID: "01USER", Roles: []string{"customer"}, TokenID: "tok-user"}
)

func TestOrgRequirePlatformAdmin(t *testing.T) {
	t.Run("无会话返回 401", func(t *testing.T) {
		c, _ := orgNewCtx(http.MethodGet, "/v1/admin/cities", "", nil)
		_, appErr := requirePlatformAdmin(c)
		assertAppErr(t, appErr, apperr.CodeUnauthenticated, 401, "缺少认证令牌")
	})
	t.Run("空用户 ID 返回 401", func(t *testing.T) {
		c, _ := orgNewCtx(http.MethodGet, "/v1/admin/cities", "", &httpapi.Session{Roles: []string{RolePlatformAdmin}})
		_, appErr := requirePlatformAdmin(c)
		assertAppErr(t, appErr, apperr.CodeUnauthenticated, 401, "")
	})
	t.Run("非平台管理员返回 403", func(t *testing.T) {
		c, _ := orgNewCtx(http.MethodGet, "/v1/admin/cities", "", orgCustomerSess)
		_, appErr := requirePlatformAdmin(c)
		assertAppErr(t, appErr, apperr.CodeForbidden, 403, "没有操作权限")
	})
	t.Run("平台管理员通过", func(t *testing.T) {
		c, _ := orgNewCtx(http.MethodGet, "/v1/admin/cities", "", orgAdminSess)
		sess, appErr := requirePlatformAdmin(c)
		if appErr != nil {
			t.Fatalf("期望通过，得到错误: %v", appErr)
		}
		if sess.UserID != "01ADMIN" {
			t.Fatalf("会话 userID = %q", sess.UserID)
		}
	})
}

func TestOrgAdminHandlersRequirePlatformAdmin(t *testing.T) {
	h := NewHandler(&orgStub{})
	cases := []struct {
		name string
		call func(c *gin.Context)
	}{
		{"GetAdminCities", func(c *gin.Context) { h.GetAdminCities(c, httpapi.GetAdminCitiesParams{}) }},
		{"PostAdminCities", func(c *gin.Context) { h.PostAdminCities(c) }},
		{"PatchAdminCity", func(c *gin.Context) { h.PatchAdminCity(c, "01CITY") }},
		{"GetAdminMerchants", func(c *gin.Context) { h.GetAdminMerchants(c, httpapi.GetAdminMerchantsParams{}) }},
		{"GetAdminMerchant", func(c *gin.Context) { h.GetAdminMerchant(c, "01M") }},
		{"PostAdminMerchants", func(c *gin.Context) { h.PostAdminMerchants(c) }},
		{"PatchAdminMerchant", func(c *gin.Context) { h.PatchAdminMerchant(c, "01M") }},
		{"PostAdminMerchantBindAgent", func(c *gin.Context) { h.PostAdminMerchantBindAgent(c, "01M") }},
		{"PostAdminMerchantTransferCity", func(c *gin.Context) { h.PostAdminMerchantTransferCity(c, "01M") }},
		{"GetAdminAgents", func(c *gin.Context) { h.GetAdminAgents(c, httpapi.GetAdminAgentsParams{}) }},
		{"PostAdminAgents", func(c *gin.Context) { h.PostAdminAgents(c) }},
		{"PatchAdminAgent", func(c *gin.Context) { h.PatchAdminAgent(c, "01A") }},
		{"PostAdminAgentCities", func(c *gin.Context) { h.PostAdminAgentCities(c, "01A") }},
		{"DeleteAdminAgentCity", func(c *gin.Context) { h.DeleteAdminAgentCity(c, "01A", "01C") }},
		{"GetAdminFeatureFlags", func(c *gin.Context) { h.GetAdminFeatureFlags(c, httpapi.GetAdminFeatureFlagsParams{}) }},
		{"PutAdminFeatureFlags", func(c *gin.Context) { h.PutAdminFeatureFlags(c) }},
		{"GetAdminFeatureFlagHistory", func(c *gin.Context) { h.GetAdminFeatureFlagHistory(c, httpapi.GetAdminFeatureFlagHistoryParams{}) }},
		{"PostAdminFeatureFlagKill", func(c *gin.Context) { h.PostAdminFeatureFlagKill(c) }},
		{"PostAdminFeatureFlagRollback", func(c *gin.Context) { h.PostAdminFeatureFlagRollback(c, "01F") }},
		{"GetAdminPilotWhitelist", func(c *gin.Context) { h.GetAdminPilotWhitelist(c, httpapi.GetAdminPilotWhitelistParams{}) }},
		{"PostAdminPilotWhitelist", func(c *gin.Context) { h.PostAdminPilotWhitelist(c) }},
		{"DeleteAdminPilotWhitelist", func(c *gin.Context) {
			h.DeleteAdminPilotWhitelist(c, httpapi.DeleteAdminPilotWhitelistParams{ScopeType: "city", ScopeId: "01C"})
		}},
		{"GetAdminAuditLogs", func(c *gin.Context) { h.GetAdminAuditLogs(c, httpapi.GetAdminAuditLogsParams{}) }},
	}
	for _, tc := range cases {
		t.Run(tc.name+"/401", func(t *testing.T) {
			c, w := orgNewCtx(http.MethodGet, "/v1/admin/x", "", nil)
			tc.call(c)
			orgWantError(t, w, 401, apperr.CodeUnauthenticated, "缺少认证令牌")
		})
		t.Run(tc.name+"/403", func(t *testing.T) {
			c, w := orgNewCtx(http.MethodGet, "/v1/admin/x", "", orgCustomerSess)
			tc.call(c)
			orgWantError(t, w, 403, apperr.CodeForbidden, "没有操作权限")
		})
	}
}

func TestOrgGetCitiesPublic(t *testing.T) {
	stub := &orgStub{listActiveCities: func(ctx context.Context) ([]City, error) {
		return []City{{ID: "01CITY", Code: "CITY001", Name: "示例城市", Timezone: "Asia/Shanghai", Status: "active"}}, nil
	}}
	h := NewHandler(stub)
	c, w := orgNewCtx(http.MethodGet, "/v1/cities", "", nil)
	h.GetCities(c)
	if w.Code != 200 {
		t.Fatalf("status = %d", w.Code)
	}
	var out []httpapi.City
	orgDecode(t, w, &out)
	if len(out) != 1 || out[0].Code != "CITY001" || out[0].Timezone != "Asia/Shanghai" {
		t.Fatalf("unexpected body: %s", w.Body.String())
	}
}

func TestOrgCitiesAdminHandlers(t *testing.T) {
	var gotInput CityInput
	stub := &orgStub{createCity: func(ctx context.Context, actor Actor, in CityInput) (*City, error) {
		gotInput = in
		if actor.ID != "01ADMIN" || actor.Role != RolePlatformAdmin || actor.RequestID != "req-org-test" {
			t.Errorf("actor = %+v", actor)
		}
		return &City{ID: "01CITY", Code: in.Code, Name: in.Name, Timezone: "Asia/Shanghai", Status: "active"}, nil
	}}
	h := NewHandler(stub)
	c, w := orgNewCtx(http.MethodPost, "/v1/admin/cities", `{"code":"CITY002","name":"新城市","timezone":"Asia/Shanghai","status":"active"}`, orgAdminSess)
	h.PostAdminCities(c)
	if w.Code != 201 {
		t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
	}
	if gotInput.Code != "CITY002" || gotInput.Name != "新城市" || gotInput.Status == nil || *gotInput.Status != "active" {
		t.Fatalf("input = %+v", gotInput)
	}
	var out httpapi.City
	orgDecode(t, w, &out)
	if out.Id != "01CITY" || out.Status != "active" {
		t.Fatalf("body = %s", w.Body.String())
	}

	t.Run("非法 JSON 400", func(t *testing.T) {
		c, w := orgNewCtx(http.MethodPost, "/v1/admin/cities", `{bad`, orgAdminSess)
		h.PostAdminCities(c)
		orgWantError(t, w, 400, apperr.CodeValidationFailed, "请求体不是合法 JSON")
	})

	t.Run("更新城市未传 status 时为 nil", func(t *testing.T) {
		gotInput = CityInput{}
		stub.updateCity = func(ctx context.Context, actor Actor, id string, in CityInput) (*City, error) {
			gotInput = in
			if id != "01CITY" {
				t.Errorf("id = %q", id)
			}
			return &City{ID: id, Code: in.Code, Name: in.Name, Timezone: in.Timezone, Status: "active"}, nil
		}
		c, w := orgNewCtx(http.MethodPatch, "/v1/admin/cities/01CITY", `{"code":"CITY002","name":"改名","timezone":"UTC"}`, orgAdminSess)
		h.PatchAdminCity(c, "01CITY")
		if w.Code != 200 {
			t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
		}
		if gotInput.Status != nil || gotInput.Timezone != "UTC" || gotInput.Name != "改名" {
			t.Fatalf("input = %+v", gotInput)
		}
	})
}

func TestCityInputFromRequest(t *testing.T) {
	in := cityInputFromRequest(httpapi.CityUpsertRequest{Code: "CITY001", Name: "城市", Timezone: "Asia/Shanghai"})
	if in.Status != nil {
		t.Fatalf("status 应为 nil")
	}
	st := httpapi.CityUpsertRequestStatus("inactive")
	in = cityInputFromRequest(httpapi.CityUpsertRequest{Code: "CITY001", Name: "城市", Timezone: "UTC", Status: &st})
	if in.Status == nil || *in.Status != "inactive" {
		t.Fatalf("status = %v", in.Status)
	}
	// 返回的指针独立于请求结构，避免别名。
	*in.Status = "active"
	if string(st) != "inactive" {
		t.Fatalf("status 被别名修改: %q", st)
	}
}

func TestOrgMerchantMerchantPatchFromBody(t *testing.T) {
	t.Run("全部字段与显式 null", func(t *testing.T) {
		c, _ := orgNewCtx(http.MethodPatch, "/", `{"name":" 新名称 ","status":null,"category":"餐饮","lat":31.2,"lng":121.5,"owner_user_id":null,"phone":"13800000000"}`, orgAdminSess)
		body, appErr := httpapi.BindObjectBody(c)
		if appErr != nil {
			t.Fatalf("bind err: %v", appErr)
		}
		p, appErr := merchantPatchFromBody(body)
		if appErr != nil {
			t.Fatalf("patch err: %v", appErr)
		}
		if !p.SetName || p.Name != " 新名称 " || !p.SetStatus || p.Status != "" {
			t.Fatalf("name/status = %+v", p)
		}
		if !p.SetCategory || p.Category == nil || *p.Category != "餐饮" {
			t.Fatalf("category = %+v", p.Category)
		}
		if !p.SetLat || p.Lat == nil || *p.Lat != 31.2 || !p.SetLng || p.Lng == nil || *p.Lng != 121.5 {
			t.Fatalf("lat/lng = %v %v", p.Lat, p.Lng)
		}
		if !p.SetOwnerUserID || p.OwnerUserID != nil {
			t.Fatalf("owner_user_id = %v / %v", p.SetOwnerUserID, p.OwnerUserID)
		}
		if !p.SetPhone || p.Phone == nil || *p.Phone != "13800000000" {
			t.Fatalf("phone = %v", p.Phone)
		}
	})
	t.Run("字段缺省不设置", func(t *testing.T) {
		c, _ := orgNewCtx(http.MethodPatch, "/", `{}`, orgAdminSess)
		body, _ := httpapi.BindObjectBody(c)
		p, appErr := merchantPatchFromBody(body)
		if appErr != nil {
			t.Fatalf("patch err: %v", appErr)
		}
		if p.SetName || p.SetCategory || p.SetDescription || p.SetAddress || p.SetPhone || p.SetLat || p.SetLng || p.SetStatus || p.SetOwnerUserID {
			t.Fatalf("未提供字段不应设置: %+v", p)
		}
	})
	t.Run("类型错误返回 400 且带字段", func(t *testing.T) {
		c, _ := orgNewCtx(http.MethodPatch, "/", `{"lat":"abc"}`, orgAdminSess)
		body, _ := httpapi.BindObjectBody(c)
		_, appErr := merchantPatchFromBody(body)
		if appErr == nil {
			t.Fatalf("期望类型校验错误")
		}
		if appErr.Code != apperr.CodeValidationFailed || appErr.HTTPStatus != 400 {
			t.Fatalf("err = %+v", appErr)
		}
		fields := fieldMessages(t, appErr)
		if fields["lat"] != "必须为数字" {
			t.Fatalf("fields = %v", fields)
		}
	})
}

func TestOrgMerchantHandlers(t *testing.T) {
	stub := &orgStub{}
	h := NewHandler(stub)

	t.Run("创建商户透传输入", func(t *testing.T) {
		var got MerchantInput
		stub.createMerchant = func(ctx context.Context, actor Actor, in MerchantInput) (*Merchant, error) {
			got = in
			return &Merchant{ID: "01M", Name: in.Name, CityID: in.CityID, Status: "onboarding"}, nil
		}
		c, w := orgNewCtx(http.MethodPost, "/v1/admin/merchants", `{"name":"夜宵店","city_id":"01CITY","owner_user_id":"01OWNER","category":"烧烤","lat":31.2,"lng":121.5,"status":"onboarding"}`, orgAdminSess)
		h.PostAdminMerchants(c)
		if w.Code != 201 {
			t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
		}
		if got.Name != "夜宵店" || got.CityID != "01CITY" || got.OwnerUserID == nil || *got.OwnerUserID != "01OWNER" || got.Lat == nil || *got.Lat != 31.2 || got.Status == nil || *got.Status != "onboarding" {
			t.Fatalf("input = %+v", got)
		}
	})

	t.Run("更新商户透传 patch", func(t *testing.T) {
		stub.updateMerchant = func(ctx context.Context, actor Actor, id string, p MerchantPatch) (*Merchant, error) {
			if id != "01M" || !p.SetName || p.Name != "新名" || !p.SetStatus || p.Status != "active" {
				t.Errorf("id=%q patch=%+v", id, p)
			}
			return &Merchant{ID: id, Name: p.Name, Status: "active"}, nil
		}
		c, w := orgNewCtx(http.MethodPatch, "/v1/admin/merchants/01M", `{"name":"新名","status":"active"}`, orgAdminSess)
		h.PatchAdminMerchant(c, "01M")
		if w.Code != 200 {
			t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
		}
	})

	t.Run("绑定代理与转移城市", func(t *testing.T) {
		stub.bindAgent = func(ctx context.Context, actor Actor, merchantID, agentID, reason string) (*Merchant, error) {
			if merchantID != "01M" || agentID != "01A" || reason != "区域调整" {
				t.Errorf("bind args = %q %q %q", merchantID, agentID, reason)
			}
			return &Merchant{ID: merchantID, Name: "商户"}, nil
		}
		c, w := orgNewCtx(http.MethodPost, "/v1/admin/merchants/01M/agent", `{"agent_id":"01A","reason":"区域调整"}`, orgAdminSess)
		h.PostAdminMerchantBindAgent(c, "01M")
		if w.Code != 200 {
			t.Fatalf("bind status = %d body=%s", w.Code, w.Body.String())
		}
		stub.transferCity = func(ctx context.Context, actor Actor, merchantID, cityID, reason string) (*Merchant, error) {
			if merchantID != "01M" || cityID != "01CITY2" || reason != "迁址" {
				t.Errorf("transfer args = %q %q %q", merchantID, cityID, reason)
			}
			return &Merchant{ID: merchantID, CityID: cityID, Name: "商户"}, nil
		}
		c, w = orgNewCtx(http.MethodPost, "/v1/admin/merchants/01M/city", `{"city_id":"01CITY2","reason":"迁址"}`, orgAdminSess)
		h.PostAdminMerchantTransferCity(c, "01M")
		if w.Code != 200 {
			t.Fatalf("transfer status = %d body=%s", w.Code, w.Body.String())
		}
	})

	t.Run("公开商户详情与列表过滤", func(t *testing.T) {
		stub.getPublic = func(ctx context.Context, id string) (*Merchant, error) {
			return &Merchant{ID: id, Name: "商户", Status: "active"}, nil
		}
		c, w := orgNewCtx(http.MethodGet, "/v1/merchants/01M", "", nil)
		h.GetMerchant(c, "01M")
		if w.Code != 200 {
			t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
		}
		var pub httpapi.MerchantPublic
		orgDecode(t, w, &pub)
		if pub.Id != "01M" || pub.Name != "商户" {
			t.Fatalf("body = %s", w.Body.String())
		}

		stub.listMerchants = func(ctx context.Context, f MerchantFilter, page Page) ([]Merchant, int64, error) {
			if f.CityID == nil || *f.CityID != "01CITY" || f.Status == nil || *f.Status != "active" {
				t.Errorf("filter = %+v", f)
			}
			if page.Page != 1 || page.PageSize != 20 {
				t.Errorf("page = %+v", page)
			}
			return []Merchant{{ID: "01M", Name: "商户", Status: "active"}}, 1, nil
		}
		c, w = orgNewCtx(http.MethodGet, "/v1/admin/merchants?city_id=01CITY&status=active", "", orgAdminSess)
		h.GetAdminMerchants(c, httpapi.GetAdminMerchantsParams{CityId: strPtr("01CITY"), Status: strPtr("active")})
		if w.Code != 200 {
			t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
		}
		var pg orgPageResp[httpapi.Merchant]
		orgDecode(t, w, &pg)
		if pg.Total != 1 || len(pg.Items) != 1 || pg.Page != 1 || pg.PageSize != 20 {
			t.Fatalf("page body = %s", w.Body.String())
		}
	})

	t.Run("分页参数非法返回 400", func(t *testing.T) {
		bad := 200
		c, w := orgNewCtx(http.MethodGet, "/v1/admin/merchants?page_size=200", "", orgAdminSess)
		h.GetAdminMerchants(c, httpapi.GetAdminMerchantsParams{PageSize: &bad})
		orgWantError(t, w, 400, apperr.CodeValidationFailed, "分页参数校验失败")
	})
}

func TestOrgAgentHandlers(t *testing.T) {
	stub := &orgStub{}
	h := NewHandler(stub)

	t.Run("创建代理", func(t *testing.T) {
		var got AgentInput
		stub.createAgent = func(ctx context.Context, actor Actor, in AgentInput) (*AgentView, error) {
			got = in
			return &AgentView{Agent: Agent{ID: "01A", Name: in.Name, Status: "active"}, CityIDs: []string{}}, nil
		}
		c, w := orgNewCtx(http.MethodPost, "/v1/admin/agents", `{"name":"代理一","contact_name":"张三","contact_phone":"13800000000","status":"active"}`, orgAdminSess)
		h.PostAdminAgents(c)
		if w.Code != 201 {
			t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
		}
		if got.Name != "代理一" || got.ContactName == nil || *got.ContactName != "张三" || got.ContactPhone == nil || *got.ContactPhone != "13800000000" || got.Status == nil || *got.Status != "active" {
			t.Fatalf("input = %+v", got)
		}
		var out httpapi.Agent
		orgDecode(t, w, &out)
		if out.Id != "01A" || out.CityIds == nil || len(*out.CityIds) != 0 {
			t.Fatalf("body = %s", w.Body.String())
		}
	})

	t.Run("更新代理仅设置出现字段", func(t *testing.T) {
		var got AgentPatch
		stub.updateAgent = func(ctx context.Context, actor Actor, id string, p AgentPatch) (*AgentView, error) {
			got = p
			return &AgentView{Agent: Agent{ID: id, Name: "代理一", Status: "suspended"}, CityIDs: []string{}}, nil
		}
		c, w := orgNewCtx(http.MethodPatch, "/v1/admin/agents/01A", `{"status":"suspended"}`, orgAdminSess)
		h.PatchAdminAgent(c, "01A")
		if w.Code != 200 {
			t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
		}
		if !got.SetStatus || got.Status != "suspended" || got.SetName || got.SetUserID || got.SetContactName || got.SetContactPhone {
			t.Fatalf("patch = %+v", got)
		}
	})

	t.Run("授权代理城市解析 RFC3339 为 UTC", func(t *testing.T) {
		var got AgentCityInput
		stub.grantAgentCity = func(ctx context.Context, actor Actor, agentID string, in AgentCityInput) (*AgentView, error) {
			got = in
			return &AgentView{Agent: Agent{ID: agentID, Name: "代理一", Status: "active"}, CityIDs: []string{in.CityID}}, nil
		}
		c, w := orgNewCtx(http.MethodPost, "/v1/admin/agents/01A/cities",
			`{"city_id":"01CITY","valid_from":"2026-01-01T08:00:00+08:00","valid_to":"2026-06-30T00:00:00Z"}`, orgAdminSess)
		h.PostAdminAgentCities(c, "01A")
		if w.Code != 200 {
			t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
		}
		wantFrom := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		wantTo := time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC)
		if got.CityID != "01CITY" || got.ValidFrom == nil || !got.ValidFrom.Equal(wantFrom) || got.ValidTo == nil || !got.ValidTo.Equal(wantTo) {
			t.Fatalf("input = %+v", got)
		}
		if got.ValidFrom.Location() != time.UTC {
			t.Fatalf("valid_from 未转换为 UTC: %v", got.ValidFrom.Location())
		}

		c, w = orgNewCtx(http.MethodPost, "/v1/admin/agents/01A/cities", `{"city_id":"01CITY","valid_from":"2026/01/01"}`, orgAdminSess)
		h.PostAdminAgentCities(c, "01A")
		orgWantError(t, w, 400, apperr.CodeValidationFailed, "请求参数校验失败")
	})

	t.Run("收回代理城市返回 204", func(t *testing.T) {
		called := false
		stub.revokeAgentCity = func(ctx context.Context, actor Actor, agentID, cityID string) error {
			called = true
			if agentID != "01A" || cityID != "01CITY" {
				t.Errorf("args = %q %q", agentID, cityID)
			}
			return nil
		}
		c, w := orgNewCtx(http.MethodDelete, "/v1/admin/agents/01A/cities/01CITY", "", orgAdminSess)
		h.DeleteAdminAgentCity(c, "01A", "01CITY")
		c.Writer.WriteHeaderNow()
		if w.Code != 204 || !called {
			t.Fatalf("status = %d called=%v", w.Code, called)
		}
	})
}

func TestOrgFeatureFlagHandlers(t *testing.T) {
	stub := &orgStub{}
	h := NewHandler(stub)

	t.Run("写入开关映射范围与值", func(t *testing.T) {
		var got FeatureFlagUpdate
		stub.putFlag = func(ctx context.Context, actor Actor, in FeatureFlagUpdate) (*FeatureFlag, error) {
			got = in
			return &FeatureFlag{ID: "01F", ScopeType: ScopePlatform, FeatureKey: in.FeatureKey, Enabled: in.Enabled, ConfigVersion: 2}, nil
		}
		c, w := orgNewCtx(http.MethodPut, "/v1/admin/feature-flags",
			`{"scope_type":"platform","feature_key":"city_agent.enabled","enabled":true,"value_json":{"ratio":0.5},"reason":"试点"}`, orgAdminSess)
		h.PutAdminFeatureFlags(c)
		if w.Code != 200 {
			t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
		}
		if got.ScopeType != "platform" || got.ScopeID != "" || got.FeatureKey != "city_agent.enabled" || !got.Enabled || got.Reason != "试点" || got.ValueJSON == nil || (*got.ValueJSON)["ratio"] != 0.5 {
			t.Fatalf("input = %+v", got)
		}
		var out httpapi.FeatureFlag
		orgDecode(t, w, &out)
		if out.Id != "01F" || out.ScopeType != "global" || out.Version != 2 {
			t.Fatalf("body = %s", w.Body.String())
		}
	})

	t.Run("Kill 与 Rollback", func(t *testing.T) {
		var killKey, killReason string
		stub.killFlag = func(ctx context.Context, actor Actor, key, reason string) (*FeatureFlag, error) {
			killKey, killReason = key, reason
			return &FeatureFlag{ID: "01F", ScopeType: ScopePlatform, FeatureKey: key, Killed: true, ConfigVersion: 3}, nil
		}
		c, w := orgNewCtx(http.MethodPost, "/v1/admin/feature-flags/kill", `{"feature_key":"city_agent.enabled","reason":"线上异常"}`, orgAdminSess)
		h.PostAdminFeatureFlagKill(c)
		if w.Code != 200 || killKey != "city_agent.enabled" || killReason != "线上异常" {
			t.Fatalf("status=%d key=%q reason=%q", w.Code, killKey, killReason)
		}

		var rbVersion int
		var rbReason string
		stub.rollbackFlag = func(ctx context.Context, actor Actor, id string, version int, reason string) (*FeatureFlag, error) {
			rbVersion, rbReason = version, reason
			return &FeatureFlag{ID: id, ScopeType: ScopePlatform, ConfigVersion: version + 1}, nil
		}
		c, w = orgNewCtx(http.MethodPost, "/v1/admin/feature-flags/01F/rollback", `{"version":2,"reason":"回退"}`, orgAdminSess)
		h.PostAdminFeatureFlagRollback(c, "01F")
		if w.Code != 200 || rbVersion != 2 || rbReason != "回退" {
			t.Fatalf("status=%d version=%d reason=%q", w.Code, rbVersion, rbReason)
		}
	})

	t.Run("查询开关与历史", func(t *testing.T) {
		stub.listFlags = func(ctx context.Context, scopeType, scopeID *string) ([]FeatureFlag, error) {
			if scopeType == nil || *scopeType != "city" || scopeID == nil || *scopeID != "01CITY" {
				t.Errorf("scope = %v %v", scopeType, scopeID)
			}
			return []FeatureFlag{{ID: "01F", ScopeType: "city", ScopeID: "01CITY", FeatureKey: "city_agent.enabled", Enabled: true, ConfigVersion: 1}}, nil
		}
		c, w := orgNewCtx(http.MethodGet, "/v1/admin/feature-flags", "", orgAdminSess)
		h.GetAdminFeatureFlags(c, httpapi.GetAdminFeatureFlagsParams{ScopeType: strPtr("city"), ScopeId: strPtr("01CITY")})
		if w.Code != 200 {
			t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
		}
		var list []httpapi.FeatureFlag
		orgDecode(t, w, &list)
		if len(list) != 1 || list[0].ScopeId == nil || *list[0].ScopeId != "01CITY" {
			t.Fatalf("body = %s", w.Body.String())
		}

		stub.listFlagHistory = func(ctx context.Context, f FlagHistoryFilter, page Page) ([]FeatureFlagHistory, int64, error) {
			if f.FeatureKey == nil || *f.FeatureKey != "city_agent.enabled" || page.Page != 1 || page.PageSize != 20 {
				t.Errorf("filter=%+v page=%+v", f, page)
			}
			return []FeatureFlagHistory{{
				ID: "01FH", FlagID: "01F", ScopeType: ScopePlatform, FeatureKey: "city_agent.enabled",
				Action: "update", BeforeJSON: []byte(`{"enabled":false}`), AfterJSON: []byte(`{"enabled":true}`),
				ConfigVersion: 2, ActorID: strPtr("01ADMIN"), Reason: strPtr("试点"),
			}}, 1, nil
		}
		c, w = orgNewCtx(http.MethodGet, "/v1/admin/feature-flags/history", "", orgAdminSess)
		h.GetAdminFeatureFlagHistory(c, httpapi.GetAdminFeatureFlagHistoryParams{FeatureKey: strPtr("city_agent.enabled")})
		if w.Code != 200 {
			t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
		}
		var hist orgPageResp[httpapi.FeatureFlagHistory]
		orgDecode(t, w, &hist)
		if hist.Total != 1 || len(hist.Items) != 1 || hist.Items[0].ChangedBy == nil || *hist.Items[0].ChangedBy != "01ADMIN" {
			t.Fatalf("body = %s", w.Body.String())
		}
		if hist.Items[0].OldValue == nil || (*hist.Items[0].OldValue)["enabled"] != false {
			t.Fatalf("old_value = %s", w.Body.String())
		}
	})
}

func TestOrgPilotWhitelistHandlers(t *testing.T) {
	stub := &orgStub{}
	h := NewHandler(stub)

	t.Run("新增白名单", func(t *testing.T) {
		var got PilotWhitelistInput
		stub.upsertPilot = func(ctx context.Context, actor Actor, in PilotWhitelistInput) (*PilotWhitelist, error) {
			got = in
			return &PilotWhitelist{ID: "01P", ScopeType: in.ScopeType, ScopeID: in.ScopeID, Status: "active", Enabled: true, ExpiresAt: in.ExpiresAt, Note: in.Note}, nil
		}
		c, w := orgNewCtx(http.MethodPost, "/v1/admin/pilot-whitelist",
			`{"scope_type":"merchant","scope_id":"01M","expires_at":"2026-12-31T00:00:00Z","note":"首批试点"}`, orgAdminSess)
		h.PostAdminPilotWhitelist(c)
		if w.Code != 201 {
			t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
		}
		wantExp := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
		if got.ScopeType != "merchant" || got.ScopeID != "01M" || got.ExpiresAt == nil || !got.ExpiresAt.Equal(wantExp) || got.Note == nil || *got.Note != "首批试点" {
			t.Fatalf("input = %+v", got)
		}
		var out httpapi.PilotWhitelistEntry
		orgDecode(t, w, &out)
		if out.Id != "01P" || out.ScopeType != "merchant" || out.ScopeId != "01M" || !out.Enabled {
			t.Fatalf("body = %s", w.Body.String())
		}
	})

	t.Run("列表过滤与删除", func(t *testing.T) {
		stub.listPilot = func(ctx context.Context, scopeType *string, page Page) ([]PilotWhitelist, int64, error) {
			if scopeType == nil || *scopeType != "city" {
				t.Errorf("scopeType = %v", scopeType)
			}
			return []PilotWhitelist{{ID: "01P", ScopeType: "city", ScopeID: "01CITY", Status: "active", Enabled: true}}, 1, nil
		}
		c, w := orgNewCtx(http.MethodGet, "/v1/admin/pilot-whitelist?scope_type=%20city%20", "", orgAdminSess)
		h.GetAdminPilotWhitelist(c, httpapi.GetAdminPilotWhitelistParams{ScopeType: strPtr(" city ")})
		if w.Code != 200 {
			t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
		}
		var pg orgPageResp[httpapi.PilotWhitelistEntry]
		orgDecode(t, w, &pg)
		if pg.Total != 1 || len(pg.Items) != 1 {
			t.Fatalf("body = %s", w.Body.String())
		}

		var delScopeType, delScopeID string
		stub.deletePilot = func(ctx context.Context, actor Actor, scopeType, scopeID string) error {
			delScopeType, delScopeID = scopeType, scopeID
			return nil
		}
		c, w = orgNewCtx(http.MethodDelete, "/v1/admin/pilot-whitelist", "", orgAdminSess)
		h.DeleteAdminPilotWhitelist(c, httpapi.DeleteAdminPilotWhitelistParams{ScopeType: "city", ScopeId: "01CITY"})
		c.Writer.WriteHeaderNow()
		if w.Code != 204 || delScopeType != "city" || delScopeID != "01CITY" {
			t.Fatalf("status=%d scope=%q/%q", w.Code, delScopeType, delScopeID)
		}
	})
}

func TestOrgAuditLogHandler(t *testing.T) {
	stub := &orgStub{}
	h := NewHandler(stub)
	from := time.Date(2026, 12, 1, 8, 0, 0, 123000000, time.FixedZone("CST", 8*3600))
	to := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	stub.listAuditLogs = func(ctx context.Context, f AuditFilter, page Page) ([]AuditLogRow, int64, error) {
		if f.ScopeType == nil || *f.ScopeType != "city" || f.ScopeID == nil || *f.ScopeID != "01CITY" || f.Action == nil || *f.Action != "city.create" {
			t.Errorf("filter = %+v", f)
		}
		if f.From == nil || *f.From != "2026-12-01T00:00:00.123Z" {
			t.Errorf("from = %v", f.From)
		}
		if f.To == nil || *f.To != "2026-12-02T00:00:00Z" {
			t.Errorf("to = %v", f.To)
		}
		if page.Page != 2 || page.PageSize != 10 {
			t.Errorf("page = %+v", page)
		}
		return []AuditLogRow{{
			ID: "01LOG", ActorID: strPtr("01ADMIN"), ActorRole: strPtr(RolePlatformAdmin), ScopeType: strPtr("city"), ScopeID: strPtr("01CITY"),
			Action: "city.create", TargetType: strPtr("city"), TargetID: strPtr("01CITY"), AfterJSON: []byte(`{"code":"CITY001"}`),
			RequestID: strPtr("req-org-test"), IP: strPtr("127.0.0.1"),
		}}, 1, nil
	}
	h.GetAdminAuditLogs(orgAdminCtxForTest(t), httpapi.GetAdminAuditLogsParams{
		Page: intPtr(2), PageSize: intPtr(10), ScopeType: strPtr("city"), ScopeId: strPtr("01CITY"), Action: strPtr("city.create"),
		From: &from, To: &to,
	})

	// 使用独立上下文以便断言响应。
	c, w := orgNewCtx(http.MethodGet, "/v1/admin/audit-logs", "", orgAdminSess)
	h.GetAdminAuditLogs(c, httpapi.GetAdminAuditLogsParams{
		Page: intPtr(2), PageSize: intPtr(10), ScopeType: strPtr("city"), ScopeId: strPtr("01CITY"), Action: strPtr("city.create"),
		From: &from, To: &to,
	})
	if w.Code != 200 {
		t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
	}
	var pg orgPageResp[httpapi.AuditLog]
	orgDecode(t, w, &pg)
	if pg.Total != 1 || len(pg.Items) != 1 || pg.Page != 2 || pg.PageSize != 10 {
		t.Fatalf("body = %s", w.Body.String())
	}
	if pg.Items[0].Action != "city.create" || pg.Items[0].TargetId == nil || *pg.Items[0].TargetId != "01CITY" {
		t.Fatalf("item = %+v", pg.Items[0])
	}
}

func orgAdminCtxForTest(t *testing.T) *gin.Context {
	t.Helper()
	c, _ := orgNewCtx(http.MethodGet, "/v1/admin/audit-logs", "", orgAdminSess)
	return c
}

func TestOrgWritePageDefaultsAndNoContent(t *testing.T) {
	c, w := orgNewCtx(http.MethodGet, "/", "", nil)
	writeNoContent(c)
	c.Writer.WriteHeaderNow()
	if w.Code != 204 {
		t.Fatalf("status = %d", w.Code)
	}
	c, w = orgNewCtx(http.MethodGet, "/", "", nil)
	writePage(c, []string{}, httpapi.Page{Page: 1, PageSize: 20}, 0)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"items":[]`) || !strings.Contains(w.Body.String(), `"total":0`) {
		t.Fatalf("body = %s", w.Body.String())
	}
}

func TestOrgActorAndDerefStr(t *testing.T) {
	c, _ := orgNewCtx(http.MethodGet, "/", "", orgAdminSess)
	a := (&Handler{}).actor(c, RolePlatformAdmin)
	if a.ID != "01ADMIN" || a.Role != RolePlatformAdmin || a.RequestID != "req-org-test" {
		t.Fatalf("actor = %+v", a)
	}
	c, _ = orgNewCtx(http.MethodGet, "/", "", nil)
	if got := (&Handler{}).actor(c, RolePlatformAdmin); got.ID != "" {
		t.Fatalf("无会话 actor.ID = %q", got.ID)
	}
	if derefStr(nil) != "" || derefStr(strPtr("x")) != "x" {
		t.Fatalf("derefStr 行为异常")
	}
}

func intPtr(v int) *int { return &v }

type orgPageResp[T any] struct {
	Items    []T `json:"items"`
	Page     int `json:"page"`
	PageSize int `json:"page_size"`
	Total    int `json:"total"`
}
