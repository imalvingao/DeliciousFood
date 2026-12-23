package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/authz"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/featureflag"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/pilot"
)

// ---- T05 单测替身 ----

type t05AuthzStore struct {
	grants map[string][]authz.GrantRow
	cities map[string]bool // userID + "|" + cityID
	err    error
}

func (s *t05AuthzStore) ListActiveGrants(_ context.Context, userID string) ([]authz.GrantRow, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.grants[userID], nil
}

func (s *t05AuthzStore) HasActiveAgentCity(_ context.Context, userID, cityID string, _ time.Time) (bool, error) {
	if s.err != nil {
		return false, s.err
	}
	return s.cities[userID+"|"+cityID], nil
}

type t05FlagStore struct {
	rows map[string][]featureflag.FlagRow
}

func (s *t05FlagStore) LoadFlags(_ context.Context, _ featureflag.Scope, key string) ([]featureflag.FlagRow, error) {
	return s.rows[key], nil
}

func t05Flags(rows ...featureflag.FlagRow) *featureflag.Resolver {
	byKey := map[string][]featureflag.FlagRow{}
	for _, r := range rows {
		byKey[r.FeatureKey] = append(byKey[r.FeatureKey], r)
	}
	return featureflag.NewResolverWithStore(&t05FlagStore{rows: byKey}, nil)
}

func t05Row(scopeType, scopeID, key string, enabled, killed bool, version int) featureflag.FlagRow {
	return featureflag.FlagRow{
		ScopeType:  scopeType,
		ScopeID:    scopeID,
		FeatureKey: key,
		Enabled:    enabled,
		Killed:     killed,
		Version:    version,
	}
}

type t05PilotStub struct {
	enabled     bool
	checkErr    *apperr.E
	checkCalls  int
	ensureCalls []string
	ensureErr   error
}

func (p *t05PilotStub) Enabled(context.Context, featureflag.Scope) bool { return p.enabled }

func (p *t05PilotStub) Check(context.Context, featureflag.Scope, pilot.Subject) *apperr.E {
	p.checkCalls++
	return p.checkErr
}

func (p *t05PilotStub) EnsureUser(_ context.Context, userID, note, _ string) error {
	p.ensureCalls = append(p.ensureCalls, userID+":"+note)
	return p.ensureErr
}

// t05CaptureServer 覆写登录与 AI 建议两个需要读取请求体的接口，用于验证守卫读取字段后请求体仍完整可读。
type t05CaptureServer struct {
	Unimplemented
	loginBody   string
	adviceType  string
	adviceCalls int
}

func (s *t05CaptureServer) PostAuthLogin(c *gin.Context) {
	b, _ := io.ReadAll(c.Request.Body)
	s.loginBody = string(b)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (s *t05CaptureServer) PostAiAdvice(c *gin.Context) {
	b, _ := io.ReadAll(c.Request.Body)
	var obj map[string]any
	_ = json.Unmarshal(b, &obj)
	if v, ok := obj["assistant_type"].(string); ok {
		s.adviceType = v
	}
	s.adviceCalls++
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func t05Bearer(token string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + token}
}

// t05Router 构造注入认证会话与可选 T05 依赖的测试路由。
func t05Router(t *testing.T, mut func(*Deps)) *gin.Engine {
	t.Helper()
	r, _ := newTestRouter(t, mut)
	return r
}

func t05ReachedHandler(status int) bool {
	return status == http.StatusOK || status == http.StatusNotImplemented
}

// ---- 路由授权规则 ----

func TestT05RouteAuthzRuleTable(t *testing.T) {
	cases := []struct {
		name       string
		method     string
		route      string
		needsRole  bool
		roles      []string
		permission string
		allowAdmin bool
		requireAC  bool
	}{
		{name: "admin dashboard", method: "GET", route: "/v1/admin/dashboard", needsRole: true, roles: []string{authz.RolePlatformAdmin}},
		{name: "admin feature flags write", method: "PUT", route: "/v1/admin/feature-flags", needsRole: true, roles: []string{authz.RolePlatformAdmin}, permission: authz.PermFlagManage},
		{name: "admin feature flag kill", method: "POST", route: "/v1/admin/feature-flags/kill", needsRole: true, roles: []string{authz.RolePlatformAdmin}, permission: authz.PermFlagManage},
		{name: "admin pilot whitelist delete", method: "DELETE", route: "/v1/admin/pilot-whitelist", needsRole: true, roles: []string{authz.RolePlatformAdmin}, permission: authz.PermFlagManage},
		{name: "admin bills adjust", method: "POST", route: "/v1/admin/bills/:id/adjust", needsRole: true, roles: []string{authz.RolePlatformAdmin}, permission: authz.PermBillingManage},
		{name: "admin tariffs post", method: "POST", route: "/v1/admin/tariffs", needsRole: true, roles: []string{authz.RolePlatformAdmin}, permission: authz.PermBillingManage},
		{name: "admin bills get", method: "GET", route: "/v1/admin/bills", needsRole: true, roles: []string{authz.RolePlatformAdmin}, permission: authz.PermBillingManage},
		{name: "admin agents post", method: "POST", route: "/v1/admin/agents", needsRole: true, roles: []string{authz.RolePlatformAdmin}, permission: authz.PermAgentGrant},
		{name: "admin agents get", method: "GET", route: "/v1/admin/agents", needsRole: true, roles: []string{authz.RolePlatformAdmin}},
		{name: "admin role grant revoke", method: "POST", route: "/v1/admin/role-grants/:id/revoke", needsRole: true, roles: []string{authz.RolePlatformAdmin}, permission: authz.PermAgentGrant},
		{name: "admin user freeze", method: "POST", route: "/v1/admin/users/:id/freeze", needsRole: true, roles: []string{authz.RolePlatformAdmin}, permission: authz.PermAgentGrant},
		{name: "admin users list", method: "GET", route: "/v1/admin/users", needsRole: true, roles: []string{authz.RolePlatformAdmin}},
		{name: "agent dashboard", method: "GET", route: "/v1/agent/dashboard", needsRole: true, roles: []string{authz.RoleCityOperator, authz.RoleCityAgent}, allowAdmin: true, requireAC: true},
		{name: "agent revenue", method: "GET", route: "/v1/agent/revenue", needsRole: true, roles: []string{authz.RoleCityOperator, authz.RoleCityAgent}, allowAdmin: true, requireAC: true},
		{name: "merchant get owner or staff", method: "GET", route: "/v1/merchant/sessions", needsRole: true, roles: []string{authz.RoleMerchantOwner, authz.RoleMerchantStaff}},
		{name: "merchant redeem staff perm", method: "POST", route: "/v1/merchant/redemptions", needsRole: true, roles: []string{authz.RoleMerchantOwner, authz.RoleMerchantStaff}, permission: authz.PermTradeRedeem},
		{name: "merchant order confirm", method: "POST", route: "/v1/merchant/orders/:id/confirm", needsRole: true, roles: []string{authz.RoleMerchantOwner, authz.RoleMerchantStaff}, permission: authz.PermTradeRedeem},
		{name: "merchant content publish", method: "POST", route: "/v1/merchant/contents", needsRole: true, roles: []string{authz.RoleMerchantOwner, authz.RoleMerchantStaff}, permission: authz.PermContentPublish},
		{name: "merchant review reply", method: "POST", route: "/v1/merchant/reviews/:id/reply", needsRole: true, roles: []string{authz.RoleMerchantOwner, authz.RoleMerchantStaff}, permission: authz.PermContentPublish},
		{name: "merchant session edit", method: "POST", route: "/v1/merchant/sessions", needsRole: true, roles: []string{authz.RoleMerchantOwner, authz.RoleMerchantStaff}, permission: authz.PermSessionEdit},
		{name: "merchant session publish", method: "POST", route: "/v1/merchant/sessions/:id/publish", needsRole: true, roles: []string{authz.RoleMerchantOwner, authz.RoleMerchantStaff}, permission: authz.PermSessionEdit},
		{name: "merchant profile write owner only", method: "PATCH", route: "/v1/merchant/profile", needsRole: true, roles: []string{authz.RoleMerchantOwner}},
		{name: "merchant staff manage owner only", method: "POST", route: "/v1/merchant/staff", needsRole: true, roles: []string{authz.RoleMerchantOwner}},
		{name: "merchant ideas accept owner only", method: "POST", route: "/v1/merchant/ideas/:id/accept", needsRole: true, roles: []string{authz.RoleMerchantOwner}},
		{name: "customer bookings no role requirement", method: "POST", route: "/v1/bookings", needsRole: false},
		{name: "customer auth me no role requirement", method: "GET", route: "/v1/auth/me", needsRole: false},
		{name: "public share resolve no role requirement", method: "POST", route: "/v1/share-cards/:token/resolve", needsRole: false},
		{name: "empty route", method: "GET", route: "", needsRole: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			chk, ok := routeAuthzRule(tc.method, tc.route)
			if ok != tc.needsRole {
				t.Fatalf("needsRole = %v, want %v (rule=%+v)", ok, tc.needsRole, chk)
			}
			if !tc.needsRole {
				return
			}
			if len(chk.Roles) != len(tc.roles) {
				t.Fatalf("roles = %v, want %v", chk.Roles, tc.roles)
			}
			for i := range tc.roles {
				if chk.Roles[i] != tc.roles[i] {
					t.Errorf("roles[%d] = %q, want %q", i, chk.Roles[i], tc.roles[i])
				}
			}
			if chk.Permission != tc.permission {
				t.Errorf("permission = %q, want %q", chk.Permission, tc.permission)
			}
			if chk.AllowPlatformAdmin != tc.allowAdmin {
				t.Errorf("AllowPlatformAdmin = %v, want %v", chk.AllowPlatformAdmin, tc.allowAdmin)
			}
			if chk.RequireAgentCity != tc.requireAC {
				t.Errorf("RequireAgentCity = %v, want %v", chk.RequireAgentCity, tc.requireAC)
			}
		})
	}
}

// ---- 权限矩阵 ----

func t05MatrixSessions() map[string]*Session {
	return map[string]*Session{
		"tok-admin":          {UserID: "u-admin", Roles: []string{authz.RolePlatformAdmin}},
		"tok-admin-flags":    {UserID: "u-admin-flags", Roles: []string{authz.RolePlatformAdmin}},
		"tok-operator":       {UserID: "u-operator", Roles: []string{authz.RoleCityOperator}},
		"tok-agent":          {UserID: "u-agent", Roles: []string{authz.RoleCityAgent}},
		"tok-agent-nocity":   {UserID: "u-agent-nocity", Roles: []string{authz.RoleCityAgent}},
		"tok-owner":          {UserID: "u-owner", Roles: []string{authz.RoleMerchantOwner}},
		"tok-staff":          {UserID: "u-staff", Roles: []string{authz.RoleMerchantStaff}},
		"tok-staff-content":  {UserID: "u-staff-content", Roles: []string{authz.RoleMerchantStaff}},
		"tok-customer":       {UserID: "u-customer", Roles: []string{authz.RoleCustomer}},
		"tok-owner-unlinked": {UserID: "u-owner-unlinked", Roles: []string{authz.RoleMerchantOwner}},
	}
}

func t05MatrixStore() *t05AuthzStore {
	grant := func(id, user, role, st, sid string, perms string) authz.GrantRow {
		g := authz.GrantRow{ID: id, UserID: user, Role: role, ScopeType: st, ScopeID: sid}
		if perms != "" {
			g.PermissionsJSON = []byte(perms)
		}
		return g
	}
	return &t05AuthzStore{
		grants: map[string][]authz.GrantRow{
			"u-admin":         {grant("g-admin", "u-admin", authz.RolePlatformAdmin, authz.ScopePlatform, "", "")},
			"u-admin-flags":   {grant("g-admin-flags", "u-admin-flags", authz.RolePlatformAdmin, authz.ScopePlatform, "", `["flag.manage"]`)},
			"u-operator":      {grant("g-op", "u-operator", authz.RoleCityOperator, authz.ScopeCity, "c1", "")},
			"u-agent":         {grant("g-agent", "u-agent", authz.RoleCityAgent, authz.ScopeCity, "c1", "")},
			"u-agent-nocity":  {grant("g-agent-nc", "u-agent-nocity", authz.RoleCityAgent, authz.ScopeCity, "c1", "")},
			"u-owner":         {grant("g-owner", "u-owner", authz.RoleMerchantOwner, authz.ScopeMerchant, "m1", "")},
			"u-staff":         {grant("g-staff", "u-staff", authz.RoleMerchantStaff, authz.ScopeMerchant, "m1", "")},
			"u-staff-content": {grant("g-staff-c", "u-staff-content", authz.RoleMerchantStaff, authz.ScopeMerchant, "m1", `["content.publish"]`)},
			// 纯顾客不持有 role_grant；拥有商户角色但商户归属不匹配时由资源层归属校验拒绝（见集成测试）。
		},
		cities: map[string]bool{"u-agent|c1": true, "u-agent-nocity|c1": false},
	}
}

func TestT05PermissionMatrix(t *testing.T) {
	r := t05Router(t, func(d *Deps) {
		d.Auth = stubSessionResolver(t05MatrixSessions())
		d.Authorizer = authz.NewAuthorizer(t05MatrixStore())
	})

	type tc struct {
		name     string
		token    string
		method   string
		target   string
		body     string
		wantCode string // 空表示应放行到 handler（501 占位）
	}
	cases := []tc{
		// platform_admin
		{name: "admin dashboard allowed", token: "tok-admin", method: "GET", target: "/v1/admin/dashboard"},
		{name: "admin feature flags allowed", token: "tok-admin", method: "PUT", target: "/v1/admin/feature-flags", body: `{}`},
		{name: "admin bills adjust allowed", token: "tok-admin", method: "POST", target: "/v1/admin/bills/b1/adjust", body: `{}`},
		{name: "admin agents post allowed", token: "tok-admin", method: "POST", target: "/v1/admin/agents", body: `{}`},
		{name: "admin on agent route allowed", token: "tok-admin", method: "GET", target: "/v1/agent/dashboard"},
		{name: "admin on merchant route forbidden", token: "tok-admin", method: "GET", target: "/v1/merchant/sessions", wantCode: apperr.CodeForbidden},
		// 受限 platform_admin（permissions_json 仅 flag.manage）
		{name: "limited admin flags allowed", token: "tok-admin-flags", method: "PUT", target: "/v1/admin/feature-flags", body: `{}`},
		{name: "limited admin kill allowed", token: "tok-admin-flags", method: "POST", target: "/v1/admin/feature-flags/kill", body: `{}`},
		{name: "limited admin pilot whitelist allowed", token: "tok-admin-flags", method: "DELETE", target: "/v1/admin/pilot-whitelist?scope_type=user&scope_id=u1"},
		{name: "limited admin agents denied", token: "tok-admin-flags", method: "POST", target: "/v1/admin/agents", body: `{}`, wantCode: apperr.CodeForbidden},
		{name: "limited admin bills denied", token: "tok-admin-flags", method: "POST", target: "/v1/admin/bills/b1/adjust", body: `{}`, wantCode: apperr.CodeForbidden},
		{name: "limited admin user freeze denied", token: "tok-admin-flags", method: "POST", target: "/v1/admin/users/u1/freeze", wantCode: apperr.CodeForbidden},
		// city_operator
		{name: "operator agent dashboard allowed", token: "tok-operator", method: "GET", target: "/v1/agent/dashboard"},
		{name: "operator admin denied", token: "tok-operator", method: "GET", target: "/v1/admin/dashboard", wantCode: apperr.CodeForbidden},
		{name: "operator merchant denied", token: "tok-operator", method: "GET", target: "/v1/merchant/sessions", wantCode: apperr.CodeForbidden},
		// city_agent（需有效 agent_city）
		{name: "agent city active allowed", token: "tok-agent", method: "GET", target: "/v1/agent/dashboard"},
		{name: "agent city inactive denied", token: "tok-agent-nocity", method: "GET", target: "/v1/agent/dashboard", wantCode: apperr.CodeForbidden},
		{name: "agent admin denied", token: "tok-agent", method: "GET", target: "/v1/admin/agents", wantCode: apperr.CodeForbidden},
		{name: "agent merchant denied", token: "tok-agent", method: "GET", target: "/v1/merchant/orders", wantCode: apperr.CodeForbidden},
		// merchant_owner
		{name: "owner session create allowed", token: "tok-owner", method: "POST", target: "/v1/merchant/sessions", body: `{}`},
		{name: "owner session list allowed", token: "tok-owner", method: "GET", target: "/v1/merchant/sessions"},
		{name: "owner profile patch allowed", token: "tok-owner", method: "PATCH", target: "/v1/merchant/profile", body: `{}`},
		{name: "owner staff post allowed", token: "tok-owner", method: "POST", target: "/v1/merchant/staff", body: `{}`},
		{name: "owner idea accept allowed", token: "tok-owner", method: "POST", target: "/v1/merchant/ideas/i1/accept", body: `{}`},
		{name: "owner content post allowed", token: "tok-owner", method: "POST", target: "/v1/merchant/contents", body: `{}`},
		{name: "owner on admin denied", token: "tok-owner", method: "GET", target: "/v1/admin/dashboard", wantCode: apperr.CodeForbidden},
		{name: "owner on agent denied", token: "tok-owner", method: "GET", target: "/v1/agent/dashboard", wantCode: apperr.CodeForbidden},
		{name: "owner without grant denied", token: "tok-owner-unlinked", method: "POST", target: "/v1/merchant/sessions", body: `{}`, wantCode: apperr.CodeForbidden},
		// merchant_staff（默认权限仅 trade.redeem）
		{name: "staff redemption post allowed", token: "tok-staff", method: "POST", target: "/v1/merchant/redemptions", body: `{}`},
		{name: "staff order confirm allowed", token: "tok-staff", method: "POST", target: "/v1/merchant/orders/o1/confirm", body: `{}`},
		{name: "staff redemption lookup allowed", token: "tok-staff", method: "GET", target: "/v1/merchant/redemptions/lookup?code=ABC"},
		{name: "staff session list allowed", token: "tok-staff", method: "GET", target: "/v1/merchant/sessions"},
		{name: "staff profile get allowed", token: "tok-staff", method: "GET", target: "/v1/merchant/profile"},
		{name: "staff session create denied", token: "tok-staff", method: "POST", target: "/v1/merchant/sessions", body: `{}`, wantCode: apperr.CodeForbidden},
		{name: "staff time-slot patch denied", token: "tok-staff", method: "PATCH", target: "/v1/merchant/time-slots", body: `{}`, wantCode: apperr.CodeForbidden},
		{name: "staff content post denied", token: "tok-staff", method: "POST", target: "/v1/merchant/contents", body: `{}`, wantCode: apperr.CodeForbidden},
		{name: "staff review reply denied", token: "tok-staff", method: "POST", target: "/v1/merchant/reviews/r1/reply", body: `{}`, wantCode: apperr.CodeForbidden},
		{name: "staff profile patch denied", token: "tok-staff", method: "PATCH", target: "/v1/merchant/profile", body: `{}`, wantCode: apperr.CodeForbidden},
		{name: "staff staff post denied", token: "tok-staff", method: "POST", target: "/v1/merchant/staff", body: `{}`, wantCode: apperr.CodeForbidden},
		{name: "staff on admin denied", token: "tok-staff", method: "GET", target: "/v1/admin/dashboard", wantCode: apperr.CodeForbidden},
		// merchant_staff（permissions_json 含 content.publish）
		{name: "content staff content post allowed", token: "tok-staff-content", method: "POST", target: "/v1/merchant/contents", body: `{}`},
		{name: "content staff content patch allowed", token: "tok-staff-content", method: "PATCH", target: "/v1/merchant/contents/c1", body: `{}`},
		{name: "content staff content delete allowed", token: "tok-staff-content", method: "DELETE", target: "/v1/merchant/contents/c1"},
		{name: "content staff media upload allowed", token: "tok-staff-content", method: "POST", target: "/v1/merchant/media/upload-url", body: `{}`},
		{name: "content staff redemption denied", token: "tok-staff-content", method: "POST", target: "/v1/merchant/redemptions", body: `{}`, wantCode: apperr.CodeForbidden},
		{name: "content staff redemption lookup denied", token: "tok-staff-content", method: "GET", target: "/v1/merchant/redemptions/lookup?code=ABC", wantCode: apperr.CodeForbidden},
		// customer
		{name: "customer bookings allowed to handler", token: "tok-customer", method: "GET", target: "/v1/bookings"},
		{name: "customer admin denied", token: "tok-customer", method: "GET", target: "/v1/admin/dashboard", wantCode: apperr.CodeForbidden},
		{name: "customer agent denied", token: "tok-customer", method: "GET", target: "/v1/agent/dashboard", wantCode: apperr.CodeForbidden},
		{name: "customer merchant denied", token: "tok-customer", method: "GET", target: "/v1/merchant/sessions", wantCode: apperr.CodeForbidden},
		// 无令牌
		{name: "no token on admin 401", token: "", method: "GET", target: "/v1/admin/dashboard", wantCode: apperr.CodeUnauthenticated},
		{name: "no token on merchant 401", token: "", method: "POST", target: "/v1/merchant/sessions", body: `{}`, wantCode: apperr.CodeUnauthenticated},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var headers map[string]string
			if c.token != "" {
				headers = t05Bearer(c.token)
			}
			w := serve(r, c.method, c.target, c.body, headers)
			if c.wantCode == "" {
				if !t05ReachedHandler(w.Code) {
					t.Fatalf("期望放行到 handler，得到 %d: %s", w.Code, w.Body.String())
				}
				return
			}
			if w.Code != http.StatusForbidden && w.Code != http.StatusUnauthorized {
				t.Fatalf("期望 %s，得到 %d: %s", c.wantCode, w.Code, w.Body.String())
			}
			env := decodeError(t, w)
			if env.Error.Code != c.wantCode {
				t.Errorf("error.code = %q, want %q; body=%s", env.Error.Code, c.wantCode, w.Body.String())
			}
		})
	}
}

func TestT05RouteAuthorizerStoreErrorReturns503(t *testing.T) {
	r := t05Router(t, func(d *Deps) {
		d.Auth = stubSessionResolver(map[string]*Session{
			"tok-admin": {UserID: "u-admin", Roles: []string{authz.RolePlatformAdmin}},
		})
		d.Authorizer = authz.NewAuthorizer(&t05AuthzStore{err: context.DeadlineExceeded})
	})
	w := serve(r, "GET", "/v1/admin/dashboard", "", t05Bearer("tok-admin"))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503; body=%s", w.Code, w.Body.String())
	}
	env := decodeError(t, w)
	if env.Error.Code != apperr.CodeDependencyUnavailable {
		t.Errorf("code = %q, want %q", env.Error.Code, apperr.CodeDependencyUnavailable)
	}
}

func TestT05AuthorizationPrecedesFeatureGuard(t *testing.T) {
	sessions := t05MatrixSessions()
	store := t05MatrixStore()
	// 开关全部关闭（默认 city_agent.enabled=false）。
	resolver := featureflag.NewResolverWithStore(&t05FlagStore{rows: map[string][]featureflag.FlagRow{}}, nil)

	r := t05Router(t, func(d *Deps) {
		d.Auth = stubSessionResolver(sessions)
		d.Authorizer = authz.NewAuthorizer(store)
		d.FeatureFlags = resolver
	})

	// 商户无代理权限：必须得到 FORBIDDEN，而非 FEATURE_DISABLED。
	w := serve(r, "GET", "/v1/agent/dashboard", "", t05Bearer("tok-owner"))
	if w.Code != http.StatusForbidden {
		t.Fatalf("owner status = %d, want 403; body=%s", w.Code, w.Body.String())
	}
	if env := decodeError(t, w); env.Error.Code != apperr.CodeForbidden {
		t.Fatalf("owner code = %q, want FORBIDDEN", env.Error.Code)
	}

	// 代理有权限但开关关闭：得到 FEATURE_DISABLED（带 feature_key）。
	w2 := serve(r, "GET", "/v1/agent/dashboard", "", t05Bearer("tok-agent"))
	if w2.Code != http.StatusForbidden {
		t.Fatalf("agent status = %d, want 403; body=%s", w2.Code, w2.Body.String())
	}
	env2 := decodeError(t, w2)
	if env2.Error.Code != apperr.CodeFeatureDisabled {
		t.Fatalf("agent code = %q, want FEATURE_DISABLED", env2.Error.Code)
	}
	if env2.Error.Details["feature_key"] != featureflag.CityAgentEnabled {
		t.Errorf("feature_key = %v, want %s", env2.Error.Details["feature_key"], featureflag.CityAgentEnabled)
	}

	// 授权通过后 FeatureGuard 写入的 scope（来自授权决策）也用于 merchant 作用域：开启城市代理后放行。
	on := t05Flags(t05Row("platform", "", featureflag.CityAgentEnabled, true, false, 1))
	rOn := t05Router(t, func(d *Deps) {
		d.Auth = stubSessionResolver(sessions)
		d.Authorizer = authz.NewAuthorizer(store)
		d.FeatureFlags = on
	})
	w3 := serve(rOn, "GET", "/v1/agent/dashboard", "", t05Bearer("tok-agent"))
	if !t05ReachedHandler(w3.Code) {
		t.Fatalf("开启后 agent status = %d, want reached handler; body=%s", w3.Code, w3.Body.String())
	}
	// 无权限者即使开关开启仍为 FORBIDDEN。
	w4 := serve(rOn, "GET", "/v1/agent/dashboard", "", t05Bearer("tok-staff"))
	if w4.Code != http.StatusForbidden || decodeError(t, w4).Error.Code != apperr.CodeForbidden {
		t.Fatalf("staff on agent with flag on: status=%d body=%s, want 403 FORBIDDEN", w4.Code, w4.Body.String())
	}
}

// ---- FeatureGuard ----

func TestT05FeatureGuardTradePaymentAndBypass(t *testing.T) {
	sessions := map[string]*Session{
		"tok-customer": {UserID: "u-customer", Roles: []string{authz.RoleCustomer}},
		"tok-owner":    {UserID: "u-owner", Roles: []string{authz.RoleMerchantOwner}},
	}
	resolver := t05Flags(t05Row("platform", "", featureflag.TradePayment, false, false, 2))
	r := t05Router(t, func(d *Deps) {
		d.Auth = stubSessionResolver(sessions)
		d.FeatureFlags = resolver
	})

	// 关闭 trade.payment：新建下单被拒绝，feature_key 正确。
	w := serve(r, "POST", "/v1/bookings", `{"merchant_id":"m1","session_id":"s1"}`, t05Bearer("tok-customer"))
	if w.Code != http.StatusForbidden {
		t.Fatalf("POST /v1/bookings status = %d, want 403; body=%s", w.Code, w.Body.String())
	}
	env := decodeError(t, w)
	if env.Error.Code != apperr.CodeFeatureDisabled {
		t.Fatalf("code = %q, want FEATURE_DISABLED", env.Error.Code)
	}
	if env.Error.Details["feature_key"] != featureflag.TradePayment {
		t.Errorf("feature_key = %v, want %s", env.Error.Details["feature_key"], featureflag.TradePayment)
	}

	// bypass_on_disable：已有订单查询/取消/退款/核销等仍允许。
	allowed := []struct {
		name   string
		method string
		target string
		body   string
	}{
		{"list bookings", "GET", "/v1/bookings", ""},
		{"get booking", "GET", "/v1/bookings/b1", ""},
		{"acknowledge change", "POST", "/v1/bookings/b1/acknowledge-change", `{}`},
		{"cancel booking", "POST", "/v1/bookings/b1/cancel", `{}`},
		{"redeem booking", "POST", "/v1/bookings/b1/redeem", `{}`},
		{"redeem token", "POST", "/v1/bookings/b1/redeem-token", `{}`},
		{"refund booking", "POST", "/v1/bookings/b1/refund", `{}`},
		{"merchant orders list", "GET", "/v1/merchant/orders", ""},
		{"merchant order confirm", "POST", "/v1/merchant/orders/o1/confirm", `{}`},
		{"merchant redemption", "POST", "/v1/merchant/redemptions", `{}`},
		{"merchant redemption lookup", "GET", "/v1/merchant/redemptions/lookup?code=X", ""},
		{"merchant bills", "GET", "/v1/merchant/bills", ""},
		{"admin bookings", "GET", "/v1/admin/bookings", ""},
		{"admin booking refund", "POST", "/v1/admin/bookings/b1/refund", `{}`},
	}
	for _, c := range allowed {
		t.Run("bypass_"+c.name, func(t *testing.T) {
			w := serve(r, c.method, c.target, c.body, t05Bearer("tok-owner"))
			if !t05ReachedHandler(w.Code) {
				t.Fatalf("status = %d, want reached handler; body=%s", w.Code, w.Body.String())
			}
		})
	}

	// 关闭 trade.payment 时支付单确认（非 bypass）仍被拒绝。
	w2 := serve(r, "POST", "/v1/payments/p1/mock-confirm", `{}`, t05Bearer("tok-customer"))
	if w2.Code != http.StatusForbidden || decodeError(t, w2).Error.Code != apperr.CodeFeatureDisabled {
		t.Fatalf("mock-confirm: status=%d body=%s, want 403 FEATURE_DISABLED", w2.Code, w2.Body.String())
	}
	// 支付回调（bypass）放行。
	w3 := serve(r, "POST", "/v1/payments/callback/wechat", `{}`, nil)
	if !t05ReachedHandler(w3.Code) {
		t.Fatalf("payment callback: status=%d body=%s, want reached handler", w3.Code, w3.Body.String())
	}
}

func TestT05FeatureGuardBookingTrialNoPayment(t *testing.T) {
	sessions := map[string]*Session{
		"tok-customer": {UserID: "u-customer", Roles: []string{authz.RoleCustomer}},
	}
	cases := []struct {
		name        string
		rows        []featureflag.FlagRow
		wantDenied  bool
		wantFeature string
	}{
		{
			name: "payment off and booking on and trial off → denied trade.payment",
			rows: []featureflag.FlagRow{
				t05Row("platform", "", featureflag.TradePayment, false, false, 1),
				t05Row("platform", "", featureflag.TradeBooking, true, false, 1),
				t05Row("platform", "", featureflag.BookingTrialNoPayment, false, false, 1),
			},
			wantDenied:  true,
			wantFeature: featureflag.TradePayment,
		},
		{
			name: "payment off and trial on → allowed trial booking",
			rows: []featureflag.FlagRow{
				t05Row("platform", "", featureflag.TradePayment, false, false, 1),
				t05Row("platform", "", featureflag.TradeBooking, true, false, 1),
				t05Row("platform", "", featureflag.BookingTrialNoPayment, true, false, 1),
			},
		},
		{
			name: "payment off and trial on but booking off → denied trade.booking",
			rows: []featureflag.FlagRow{
				t05Row("platform", "", featureflag.TradePayment, false, false, 1),
				t05Row("platform", "", featureflag.TradeBooking, false, false, 1),
				t05Row("platform", "", featureflag.BookingTrialNoPayment, true, false, 1),
			},
			wantDenied:  true,
			wantFeature: featureflag.TradeBooking,
		},
		{
			name: "payment on and booking off → denied trade.booking",
			rows: []featureflag.FlagRow{
				t05Row("platform", "", featureflag.TradePayment, true, false, 1),
				t05Row("platform", "", featureflag.TradeBooking, false, false, 1),
				t05Row("platform", "", featureflag.BookingTrialNoPayment, true, false, 1),
			},
			wantDenied:  true,
			wantFeature: featureflag.TradeBooking,
		},
		{
			name: "payment on and booking on → allowed",
			rows: []featureflag.FlagRow{
				t05Row("platform", "", featureflag.TradePayment, true, false, 1),
				t05Row("platform", "", featureflag.TradeBooking, true, false, 1),
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := t05Router(t, func(d *Deps) {
				d.Auth = stubSessionResolver(sessions)
				d.FeatureFlags = t05Flags(c.rows...)
			})
			w := serve(r, "POST", "/v1/bookings", `{"session_id":"s1"}`, t05Bearer("tok-customer"))
			if !c.wantDenied {
				if !t05ReachedHandler(w.Code) {
					t.Fatalf("status=%d body=%s, want reached handler", w.Code, w.Body.String())
				}
				return
			}
			if w.Code != http.StatusForbidden {
				t.Fatalf("status=%d body=%s, want 403", w.Code, w.Body.String())
			}
			env := decodeError(t, w)
			if env.Error.Code != apperr.CodeFeatureDisabled {
				t.Fatalf("code=%q, want FEATURE_DISABLED", env.Error.Code)
			}
			if env.Error.Details["feature_key"] != c.wantFeature {
				t.Errorf("feature_key=%v, want %s", env.Error.Details["feature_key"], c.wantFeature)
			}
		})
	}
}

func TestT05FeatureGuardContentPublishBypass(t *testing.T) {
	sessions := map[string]*Session{
		"tok-customer": {UserID: "u-customer", Roles: []string{authz.RoleCustomer}},
		"tok-owner":    {UserID: "u-owner", Roles: []string{authz.RoleMerchantOwner}},
	}
	resolver := t05Flags(
		t05Row("platform", "", featureflag.ContentPublish, false, false, 3),
		t05Row("platform", "", featureflag.CityAgentEnabled, true, false, 1),
	)
	r := t05Router(t, func(d *Deps) {
		d.Auth = stubSessionResolver(sessions)
		d.FeatureFlags = resolver
	})

	denied := []struct {
		name   string
		method string
		target string
		body   string
	}{
		{"create distribution task", "POST", "/v1/distribution-tasks", `{}`},
		{"submit distribution task", "POST", "/v1/distribution-tasks/t1/submit", `{}`},
		{"agent create distribution task", "POST", "/v1/agent/distribution-tasks", `{}`},
	}
	for _, c := range denied {
		t.Run("denied_"+c.name, func(t *testing.T) {
			w := serve(r, c.method, c.target, c.body, t05Bearer("tok-owner"))
			if w.Code != http.StatusForbidden {
				t.Fatalf("status=%d body=%s, want 403", w.Code, w.Body.String())
			}
			env := decodeError(t, w)
			if env.Error.Code != apperr.CodeFeatureDisabled || env.Error.Details["feature_key"] != featureflag.ContentPublish {
				t.Fatalf("resp = %+v, want FEATURE_DISABLED content.publish", env.Error)
			}
		})
	}

	allowed := []struct {
		name   string
		method string
		target string
		body   string
	}{
		{"list distribution tasks", "GET", "/v1/distribution-tasks", ""},
		{"get distribution task", "GET", "/v1/distribution-tasks/t1", ""},
		{"patch distribution task", "PATCH", "/v1/distribution-tasks/t1", `{}`},
		{"attribution", "GET", "/v1/distribution-tasks/t1/attribution", ""},
		{"withdraw", "POST", "/v1/distribution-tasks/t1/withdraw", `{}`},
		{"manual publish", "POST", "/v1/distribution-tasks/t1/manual-publish", `{}`},
		{"admin list tasks", "GET", "/v1/admin/distribution-tasks", ""},
		{"admin approve task", "POST", "/v1/admin/distribution-tasks/t1/approve", `{}`},
		{"admin reject task", "POST", "/v1/admin/distribution-tasks/t1/reject", `{}`},
	}
	for _, c := range allowed {
		t.Run("bypass_"+c.name, func(t *testing.T) {
			w := serve(r, c.method, c.target, c.body, t05Bearer("tok-customer"))
			if !t05ReachedHandler(w.Code) {
				t.Fatalf("status=%d body=%s, want reached handler", w.Code, w.Body.String())
			}
		})
	}
}

func TestT05FeatureGuardDynamicLoginProvider(t *testing.T) {
	cases := []struct {
		name        string
		rows        []featureflag.FlagRow
		provider    string
		wantDenied  bool
		wantFeature string
	}{
		{name: "external provider denied by default", provider: "douyin", wantDenied: true, wantFeature: featureflag.ChannelExternal},
		{name: "external provider denied explicit off", rows: []featureflag.FlagRow{t05Row("platform", "", featureflag.ChannelExternal, false, false, 1)}, provider: "douyin", wantDenied: true, wantFeature: featureflag.ChannelExternal},
		{name: "external provider allowed when on", rows: []featureflag.FlagRow{t05Row("platform", "", featureflag.ChannelExternal, true, false, 1)}, provider: "douyin"},
		{name: "external provider killed denies", rows: []featureflag.FlagRow{t05Row("platform", "", featureflag.ChannelExternal, true, true, 2)}, provider: "douyin", wantDenied: true, wantFeature: featureflag.ChannelExternal},
		{name: "password builtin always allowed", provider: "password"},
		{name: "wechat miniapp builtin allowed", provider: "wechat_miniapp"},
		{name: "wechat mini builtin allowed", provider: "wechat_mini"},
		{name: "empty provider allowed to handler", provider: ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := &t05CaptureServer{}
			r := t05Router(t, func(d *Deps) {
				d.Server = srv
				d.FeatureFlags = t05Flags(c.rows...)
			})
			body := `{"provider":"` + c.provider + `","credential":{"code":"TEST_CODE"}}`
			w := serve(r, "POST", "/v1/auth/login", body, nil)
			if c.wantDenied {
				if w.Code != http.StatusForbidden {
					t.Fatalf("status=%d body=%s, want 403", w.Code, w.Body.String())
				}
				env := decodeError(t, w)
				if env.Error.Code != apperr.CodeFeatureDisabled {
					t.Fatalf("code=%q, want FEATURE_DISABLED", env.Error.Code)
				}
				if env.Error.Details["feature_key"] != c.wantFeature {
					t.Errorf("feature_key=%v, want %s", env.Error.Details["feature_key"], c.wantFeature)
				}
				return
			}
			if w.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s, want 200", w.Code, w.Body.String())
			}
			if srv.loginBody != body {
				t.Errorf("handler 读到的请求体 = %q, want %q（守卫读取字段后必须完整回填）", srv.loginBody, body)
			}
		})
	}
}

func TestT05FeatureGuardDynamicAIAdvice(t *testing.T) {
	sessions := map[string]*Session{
		"tok-owner": {UserID: "u-owner", Roles: []string{authz.RoleMerchantOwner}},
	}
	allOn := []featureflag.FlagRow{
		t05Row("platform", "", featureflag.AIMaterial, true, false, 1),
		t05Row("platform", "", featureflag.AIBusiness, true, false, 1),
		t05Row("platform", "", featureflag.AICity, true, false, 1),
	}
	allOff := []featureflag.FlagRow{
		t05Row("platform", "", featureflag.AIMaterial, false, false, 1),
		t05Row("platform", "", featureflag.AIBusiness, false, false, 1),
		t05Row("platform", "", featureflag.AICity, false, false, 1),
	}
	materialOff := []featureflag.FlagRow{
		t05Row("platform", "", featureflag.AIMaterial, false, false, 1),
		t05Row("platform", "", featureflag.AIBusiness, true, false, 1),
		t05Row("platform", "", featureflag.AICity, true, false, 1),
	}
	onlyCity := []featureflag.FlagRow{
		t05Row("platform", "", featureflag.AIMaterial, false, false, 1),
		t05Row("platform", "", featureflag.AIBusiness, false, false, 1),
		t05Row("platform", "", featureflag.AICity, true, false, 1),
	}

	cases := []struct {
		name        string
		rows        []featureflag.FlagRow
		assistant   string
		wantDenied  bool
		wantFeature string
	}{
		{name: "material on allowed", rows: allOn, assistant: "material"},
		{name: "business on allowed", rows: allOn, assistant: "business"},
		{name: "city on allowed", rows: allOn, assistant: "city"},
		{name: "material off denied", rows: materialOff, assistant: "material", wantDenied: true, wantFeature: featureflag.AIMaterial},
		{name: "business off denied", rows: allOff, assistant: "business", wantDenied: true, wantFeature: featureflag.AIBusiness},
		{name: "city off denied", rows: allOff, assistant: "city", wantDenied: true, wantFeature: featureflag.AICity},
		{name: "unknown assistant type passes to handler 400", rows: allOff, assistant: "unknown"},
		{name: "empty assistant type passes to handler 400", rows: allOff, assistant: ""},
		{name: "ai any: all off denied on list", rows: allOff, assistant: "__GET__", wantDenied: true, wantFeature: featureflag.AIMaterial},
		{name: "ai any: city only allows list", rows: onlyCity, assistant: "__GET__"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := &t05CaptureServer{}
			r := t05Router(t, func(d *Deps) {
				d.Server = srv
				d.Auth = stubSessionResolver(sessions)
				d.FeatureFlags = t05Flags(c.rows...)
			})
			var w = serve(r, "POST", "/v1/ai/advice", `{"assistant_type":"`+c.assistant+`","prompt":"TEST"}`, t05Bearer("tok-owner"))
			if c.assistant == "__GET__" {
				w = serve(r, "GET", "/v1/ai/advice", "", t05Bearer("tok-owner"))
			}
			if c.wantDenied {
				if w.Code != http.StatusForbidden {
					t.Fatalf("status=%d body=%s, want 403", w.Code, w.Body.String())
				}
				env := decodeError(t, w)
				if env.Error.Code != apperr.CodeFeatureDisabled {
					t.Fatalf("code=%q, want FEATURE_DISABLED", env.Error.Code)
				}
				if env.Error.Details["feature_key"] != c.wantFeature {
					t.Errorf("feature_key=%v, want %s", env.Error.Details["feature_key"], c.wantFeature)
				}
				return
			}
			if c.assistant == "__GET__" {
				if !t05ReachedHandler(w.Code) {
					t.Fatalf("GET /v1/ai/advice status=%d body=%s, want reached handler", w.Code, w.Body.String())
				}
				return
			}
			if w.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s, want 200", w.Code, w.Body.String())
			}
			if srv.adviceType != c.assistant {
				t.Errorf("handler 读到的 assistant_type = %q, want %q", srv.adviceType, c.assistant)
			}
		})
	}
}

func TestT05FeatureGuardKillAndPrecedence(t *testing.T) {
	sessions := map[string]*Session{
		"tok-owner": {UserID: "u-owner", Roles: []string{authz.RoleMerchantOwner}},
		"tok-agent": {UserID: "u-agent", Roles: []string{authz.RoleCityAgent}},
	}
	store := &t05AuthzStore{
		grants: map[string][]authz.GrantRow{
			"u-owner": {{ID: "g1", UserID: "u-owner", Role: authz.RoleMerchantOwner, ScopeType: authz.ScopeMerchant, ScopeID: "m1"}},
			"u-agent": {{ID: "g2", UserID: "u-agent", Role: authz.RoleCityAgent, ScopeType: authz.ScopeCity, ScopeID: "c1"}},
		},
		cities: map[string]bool{"u-agent|c1": true},
	}

	cases := []struct {
		name         string
		rows         []featureflag.FlagRow
		method       string
		target       string
		token        string
		wantDenied   bool
		wantFeature  string
		wantKillNote string
	}{
		{
			name: "merchant overrides platform off",
			rows: []featureflag.FlagRow{
				t05Row("platform", "", featureflag.TradeBooking, false, false, 1),
				t05Row("merchant", "m1", featureflag.TradeBooking, true, false, 2),
			},
			method: "POST", target: "/v1/merchant/sessions", token: "tok-owner",
		},
		{
			name: "merchant off overrides platform on",
			rows: []featureflag.FlagRow{
				t05Row("platform", "", featureflag.TradeBooking, true, false, 1),
				t05Row("merchant", "m1", featureflag.TradeBooking, false, false, 2),
			},
			method: "POST", target: "/v1/merchant/sessions", token: "tok-owner",
			wantDenied: true, wantFeature: featureflag.TradeBooking,
		},
		{
			name: "merchant on does not override platform kill",
			rows: []featureflag.FlagRow{
				t05Row("platform", "", featureflag.TradeBooking, true, true, 3),
				t05Row("merchant", "m1", featureflag.TradeBooking, true, false, 2),
			},
			method: "POST", target: "/v1/merchant/sessions", token: "tok-owner",
			wantDenied: true, wantFeature: featureflag.TradeBooking, wantKillNote: "killed",
		},
		{
			name: "merchant kill denies even when platform on",
			rows: []featureflag.FlagRow{
				t05Row("platform", "", featureflag.TradeBooking, true, false, 1),
				t05Row("merchant", "m1", featureflag.TradeBooking, true, true, 2),
			},
			method: "POST", target: "/v1/merchant/sessions", token: "tok-owner",
			wantDenied: true, wantFeature: featureflag.TradeBooking, wantKillNote: "killed",
		},
		{
			name: "path merchant scope: agent merchant detail denied by merchant row",
			rows: []featureflag.FlagRow{
				t05Row("platform", "", featureflag.CityAgentEnabled, true, false, 1),
				t05Row("merchant", "m1", featureflag.CityAgentEnabled, false, false, 2),
			},
			method: "GET", target: "/v1/agent/merchants/m1", token: "tok-agent",
			wantDenied: true, wantFeature: featureflag.CityAgentEnabled,
		},
		{
			name: "agent extra key: agent_revenue off denies revenue",
			rows: []featureflag.FlagRow{
				t05Row("platform", "", featureflag.CityAgentEnabled, true, false, 1),
				t05Row("platform", "", featureflag.AgentRevenueEnabled, false, false, 1),
			},
			method: "GET", target: "/v1/agent/revenue", token: "tok-agent",
			wantDenied: true, wantFeature: featureflag.AgentRevenueEnabled,
		},
		{
			name: "agent extra key: city_agent off denies revenue even if revenue on",
			rows: []featureflag.FlagRow{
				t05Row("platform", "", featureflag.CityAgentEnabled, false, false, 1),
				t05Row("platform", "", featureflag.AgentRevenueEnabled, true, false, 1),
			},
			method: "GET", target: "/v1/agent/revenue", token: "tok-agent",
			wantDenied: true, wantFeature: featureflag.CityAgentEnabled,
		},
		{
			name: "agent extra key: both on allows revenue",
			rows: []featureflag.FlagRow{
				t05Row("platform", "", featureflag.CityAgentEnabled, true, false, 1),
				t05Row("platform", "", featureflag.AgentRevenueEnabled, true, false, 1),
			},
			method: "GET", target: "/v1/agent/revenue", token: "tok-agent",
		},
		{
			name: "agent channel accounts needs city_official_account",
			rows: []featureflag.FlagRow{
				t05Row("platform", "", featureflag.CityAgentEnabled, true, false, 1),
				t05Row("platform", "", featureflag.CityOfficialAccountEnable, false, false, 1),
			},
			method: "GET", target: "/v1/agent/channel-accounts", token: "tok-agent",
			wantDenied: true, wantFeature: featureflag.CityOfficialAccountEnable,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := t05Router(t, func(d *Deps) {
				d.Auth = stubSessionResolver(sessions)
				d.Authorizer = authz.NewAuthorizer(store)
				d.FeatureFlags = t05Flags(c.rows...)
			})
			w := serve(r, c.method, c.target, `{}`, t05Bearer(c.token))
			if !c.wantDenied {
				if !t05ReachedHandler(w.Code) {
					t.Fatalf("status=%d body=%s, want reached handler", w.Code, w.Body.String())
				}
				return
			}
			if w.Code != http.StatusForbidden {
				t.Fatalf("status=%d body=%s, want 403", w.Code, w.Body.String())
			}
			env := decodeError(t, w)
			if env.Error.Code != apperr.CodeFeatureDisabled {
				t.Fatalf("code=%q, want FEATURE_DISABLED", env.Error.Code)
			}
			if env.Error.Details["feature_key"] != c.wantFeature {
				t.Errorf("feature_key=%v, want %s", env.Error.Details["feature_key"], c.wantFeature)
			}
		})
	}
}

func TestT05FeatureGuardIgnoresRequestBodyScope(t *testing.T) {
	sessions := map[string]*Session{
		"tok-customer": {UserID: "u-customer", Roles: []string{authz.RoleCustomer}},
	}
	// 商户 m2 关闭 trade.payment；顾客请求体中伪造 merchant_id=m2 不得影响作用域判定。
	resolver := t05Flags(t05Row("merchant", "m2", featureflag.TradePayment, false, false, 1))
	r := t05Router(t, func(d *Deps) {
		d.Auth = stubSessionResolver(sessions)
		d.FeatureFlags = resolver
	})
	w := serve(r, "POST", "/v1/bookings", `{"merchant_id":"m2","session_id":"s1"}`, t05Bearer("tok-customer"))
	if !t05ReachedHandler(w.Code) {
		t.Fatalf("请求体 merchant_id 不应参与作用域判定: status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestT05FeatureGuardMergedConfigAndOverrides(t *testing.T) {
	// 仅验证 Resolver 通过 httpapi 路由作用域后按最细粒度生效（与 featureflag 包单测互补）。
	resolver := featureflag.NewResolverWithStore(&t05FlagStore{rows: map[string][]featureflag.FlagRow{}}, map[string]bool{
		featureflag.TradePayment: false,
	})
	r := t05Router(t, func(d *Deps) {
		d.Auth = stubSessionResolver(map[string]*Session{
			"tok-customer": {UserID: "u-customer", Roles: []string{authz.RoleCustomer}},
		})
		d.FeatureFlags = resolver
	})
	w := serve(r, "POST", "/v1/bookings", `{}`, t05Bearer("tok-customer"))
	if w.Code != http.StatusForbidden || decodeError(t, w).Error.Details["feature_key"] != featureflag.TradePayment {
		t.Fatalf("env override 未生效: status=%d body=%s", w.Code, w.Body.String())
	}
}

// ---- PilotWhitelist ----

func TestT05PilotGatedRouteTable(t *testing.T) {
	gated := map[string]bool{
		"GET /v1/bookings":                       true,
		"POST /v1/bookings":                      true,
		"POST /v1/bookings/:id/review":           true,
		"POST /v1/ideas":                         true,
		"POST /v1/ideas/:id/comments":            true,
		"POST /v1/ideas/:id/votes":               true,
		"DELETE /v1/ideas/:id/votes":             true,
		"POST /v1/merchants/:id/follow":          true,
		"DELETE /v1/merchants/:id/follow":        true,
		"POST /v1/content/:id/reactions":         true,
		"DELETE /v1/content/:id/reactions":       true,
		"POST /v1/reviews/:id/reactions":         true,
		"POST /v1/moderation/reports":            true,
		"POST /v1/moderation/cases/:id/appeal":   true,
		"GET /v1/moderation/mine":                true,
		"POST /v1/share-events":                  true,
		"GET /v1/merchants/:id":                  false,
		"GET /v1/bookings/:id":                   false,
		"POST /v1/merchant/sessions":             false,
		"GET /v1/admin/dashboard":                false,
		"GET /v1/agent/dashboard":                false,
		"POST /v1/auth/login":                    false,
		"POST /v1/share-cards/:token/resolve":    false,
		"POST /v1/distribution-tasks":            false,
		"POST /v1/reviews/:id/unrelated-unknown": false,
	}
	for key, want := range gated {
		parts := strings.SplitN(key, " ", 2)
		if got := pilotGatedRoute(parts[0], parts[1]); got != want {
			t.Errorf("pilotGatedRoute(%q, %q) = %v, want %v", parts[0], parts[1], got, want)
		}
	}
}

func TestT05PilotWhitelistMiddleware(t *testing.T) {
	sessions := map[string]*Session{
		"tok-customer": {UserID: "u-customer", Roles: []string{authz.RoleCustomer}},
		"tok-owner":    {UserID: "u-owner", Roles: []string{authz.RoleMerchantOwner}},
		"tok-staff":    {UserID: "u-staff", Roles: []string{authz.RoleMerchantStaff}},
		"tok-agent":    {UserID: "u-agent", Roles: []string{authz.RoleCityAgent}},
	}
	newRouter := func(stub *t05PilotStub) *gin.Engine {
		return t05Router(t, func(d *Deps) {
			d.Auth = stubSessionResolver(sessions)
			d.Pilot = stub
		})
	}

	t.Run("customer not whitelisted denied 403 WHITELIST_REQUIRED", func(t *testing.T) {
		stub := &t05PilotStub{enabled: true, checkErr: apperr.WhitelistRequired("")}
		r := newRouter(stub)
		w := serve(r, "POST", "/v1/bookings", `{"session_id":"s1"}`, t05Bearer("tok-customer"))
		if w.Code != http.StatusForbidden {
			t.Fatalf("status=%d body=%s, want 403", w.Code, w.Body.String())
		}
		env := decodeError(t, w)
		if env.Error.Code != apperr.CodeWhitelistRequired {
			t.Fatalf("code=%q, want WHITELIST_REQUIRED", env.Error.Code)
		}
		if stub.checkCalls != 1 {
			t.Errorf("checkCalls=%d, want 1", stub.checkCalls)
		}
	})

	t.Run("customer whitelisted passes", func(t *testing.T) {
		stub := &t05PilotStub{enabled: true}
		r := newRouter(stub)
		w := serve(r, "POST", "/v1/bookings", `{"session_id":"s1"}`, t05Bearer("tok-customer"))
		if !t05ReachedHandler(w.Code) {
			t.Fatalf("status=%d body=%s, want reached handler", w.Code, w.Body.String())
		}
		if stub.checkCalls != 1 {
			t.Errorf("checkCalls=%d, want 1", stub.checkCalls)
		}
	})

	t.Run("whitelist only disabled passes without check", func(t *testing.T) {
		stub := &t05PilotStub{enabled: false, checkErr: apperr.WhitelistRequired("")}
		r := newRouter(stub)
		w := serve(r, "GET", "/v1/bookings", "", t05Bearer("tok-customer"))
		if !t05ReachedHandler(w.Code) {
			t.Fatalf("status=%d body=%s, want reached handler", w.Code, w.Body.String())
		}
		if stub.checkCalls != 0 {
			t.Errorf("checkCalls=%d, want 0", stub.checkCalls)
		}
	})

	for _, tok := range []string{"tok-owner", "tok-staff", "tok-agent"} {
		t.Run("privileged session bypasses check: "+tok, func(t *testing.T) {
			stub := &t05PilotStub{enabled: true, checkErr: apperr.WhitelistRequired("")}
			r := newRouter(stub)
			w := serve(r, "GET", "/v1/bookings", "", t05Bearer(tok))
			if !t05ReachedHandler(w.Code) {
				t.Fatalf("status=%d body=%s, want reached handler", w.Code, w.Body.String())
			}
			if stub.checkCalls != 0 {
				t.Errorf("checkCalls=%d, want 0", stub.checkCalls)
			}
		})
	}

	t.Run("moderation mine gated for customer", func(t *testing.T) {
		stub := &t05PilotStub{enabled: true, checkErr: apperr.WhitelistRequired("")}
		r := newRouter(stub)
		w := serve(r, "GET", "/v1/moderation/mine", "", t05Bearer("tok-customer"))
		if w.Code != http.StatusForbidden || decodeError(t, w).Error.Code != apperr.CodeWhitelistRequired {
			t.Fatalf("status=%d body=%s, want 403 WHITELIST_REQUIRED", w.Code, w.Body.String())
		}
	})

	t.Run("public browse route not gated", func(t *testing.T) {
		stub := &t05PilotStub{enabled: true, checkErr: apperr.WhitelistRequired("")}
		r := newRouter(stub)
		w := serve(r, "GET", "/v1/merchants/m1", "", nil)
		if !t05ReachedHandler(w.Code) {
			t.Fatalf("status=%d body=%s, want reached handler", w.Code, w.Body.String())
		}
		if stub.checkCalls != 0 {
			t.Errorf("checkCalls=%d, want 0", stub.checkCalls)
		}
	})

	t.Run("share token resolve with bearer auto-adds user", func(t *testing.T) {
		stub := &t05PilotStub{enabled: true, checkErr: apperr.WhitelistRequired("")}
		r := newRouter(stub)
		w := serve(r, "POST", "/v1/share-cards/tok123/resolve", `{}`, t05Bearer("tok-customer"))
		if !t05ReachedHandler(w.Code) {
			t.Fatalf("status=%d body=%s, want reached handler", w.Code, w.Body.String())
		}
		if len(stub.ensureCalls) != 1 || stub.ensureCalls[0] != "u-customer:share_token_entry" {
			t.Fatalf("ensureCalls = %v, want [u-customer:share_token_entry]", stub.ensureCalls)
		}
		if stub.checkCalls != 0 {
			t.Errorf("checkCalls=%d, want 0（分享入口自动放行）", stub.checkCalls)
		}
	})

	t.Run("share token resolve anonymous does not auto-add", func(t *testing.T) {
		stub := &t05PilotStub{enabled: true, checkErr: apperr.WhitelistRequired("")}
		r := newRouter(stub)
		w := serve(r, "POST", "/v1/share-cards/tok123/resolve", `{}`, nil)
		if !t05ReachedHandler(w.Code) {
			t.Fatalf("status=%d body=%s, want reached handler", w.Code, w.Body.String())
		}
		if len(stub.ensureCalls) != 0 {
			t.Errorf("ensureCalls = %v, want empty", stub.ensureCalls)
		}
	})

	t.Run("share token resolve invalid bearer does not auto-add", func(t *testing.T) {
		stub := &t05PilotStub{enabled: true, checkErr: apperr.WhitelistRequired("")}
		r := newRouter(stub)
		w := serve(r, "POST", "/v1/share-cards/tok123/resolve", `{}`, t05Bearer("bad-token"))
		if !t05ReachedHandler(w.Code) {
			t.Fatalf("status=%d body=%s, want reached handler", w.Code, w.Body.String())
		}
		if len(stub.ensureCalls) != 0 {
			t.Errorf("ensureCalls = %v, want empty", stub.ensureCalls)
		}
	})
}

func TestT05FeatureGuardPrecedesPilotWhitelist(t *testing.T) {
	stub := &t05PilotStub{enabled: true, checkErr: apperr.WhitelistRequired("")}
	r := t05Router(t, func(d *Deps) {
		d.Auth = stubSessionResolver(map[string]*Session{
			"tok-customer": {UserID: "u-customer", Roles: []string{authz.RoleCustomer}},
		})
		d.FeatureFlags = t05Flags(t05Row("platform", "", featureflag.TradePayment, false, false, 1))
		d.Pilot = stub
	})
	w := serve(r, "POST", "/v1/bookings", `{}`, t05Bearer("tok-customer"))
	if w.Code != http.StatusForbidden || decodeError(t, w).Error.Code != apperr.CodeFeatureDisabled {
		t.Fatalf("status=%d body=%s, want 403 FEATURE_DISABLED（开关先于白名单）", w.Code, w.Body.String())
	}
	if stub.checkCalls != 0 {
		t.Errorf("checkCalls=%d, want 0（开关拒绝后不再校验白名单）", stub.checkCalls)
	}
}

// ---- nil-safe / 兼容性 ----

func TestT05MiddlewareNilSafeNoOps(t *testing.T) {
	// 全部 T05 依赖为 nil 时，中间件必须完全 no-op（现有契约/认证测试依赖此行为）。
	r := t05Router(t, func(d *Deps) {
		d.Auth = stubSessionResolver(map[string]*Session{
			"tok-customer": {UserID: "u-customer", Roles: []string{authz.RoleCustomer}},
		})
	})
	w := serve(r, "GET", "/v1/bookings", "", t05Bearer("tok-customer"))
	if !t05ReachedHandler(w.Code) {
		t.Fatalf("status=%d body=%s, want reached handler", w.Code, w.Body.String())
	}
	// 公开路由正常。
	w2 := serve(r, "POST", "/v1/auth/login", `{"provider":"password"}`, nil)
	if !t05ReachedHandler(w2.Code) {
		t.Fatalf("login status=%d body=%s, want reached handler", w2.Code, w2.Body.String())
	}
}

func TestT05ConvertNilDBMiddlewareNoPanic(t *testing.T) {
	// 直接构造各中间件（依赖 nil）验证完全 no-op。
	r := gin.New()
	r.Use(
		RequestID(),
		RouteAuthorizer(nil, nil),
		FeatureGuard(nil, nil),
		PilotWhitelist(nil, nil, nil),
		Audit(nil),
		func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"ok": true}) },
	)
	r.GET("/v1/bookings", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"ok": true}) })
	w := serve(r, "GET", "/v1/bookings", "", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s, want 200", w.Code, w.Body.String())
	}
}
