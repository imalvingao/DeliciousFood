package user

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
)

// userStub 嵌入 Service 接口，仅覆盖测试用到的方法。
type userStub struct {
	Service

	lastActor *Actor

	authorizeAdmin        func(ctx context.Context, userID string) error
	login                 func(ctx context.Context, in LoginInput) (*LoginResult, error)
	exchangeLoginCode     func(ctx context.Context, provider, appID, code string) (string, error)
	getAuthMe             func(ctx context.Context, userID string) (*AuthMe, error)
	listIdentities        func(ctx context.Context, userID string) ([]UserIdentity, error)
	bindIdentity          func(ctx context.Context, actor Actor, userID string, in BindInput) (*UserIdentity, error)
	unbindIdentity        func(ctx context.Context, actor Actor, userID, identityID string) error
	logout                func(ctx context.Context, userID, sessionID string) error
	followMerchant        func(ctx context.Context, actor Actor, userID, merchantID string) error
	unfollowMerchant      func(ctx context.Context, actor Actor, userID, merchantID string) error
	listFollows           func(ctx context.Context, userID string, page Page) ([]MerchantRef, int64, error)
	getMerchantProfile    func(ctx context.Context, userID string) (*MerchantRef, error)
	updateMerchantProfile func(ctx context.Context, actor Actor, userID string, p MerchantProfilePatch) (*MerchantRef, error)
	listMerchantStaff     func(ctx context.Context, userID string) ([]RoleGrant, error)
	addMerchantStaff      func(ctx context.Context, actor Actor, userID string, in StaffInput) (*RoleGrant, error)
	updateMerchantStaff   func(ctx context.Context, actor Actor, userID, grantID string, p StaffPatch) (*RoleGrant, error)
	removeMerchantStaff   func(ctx context.Context, actor Actor, userID, grantID string) error
	listUsers             func(ctx context.Context, q string, page Page) ([]User, int64, error)
	freezeUser            func(ctx context.Context, actor Actor, userID, reason string) (*User, error)
	unfreezeUser          func(ctx context.Context, actor Actor, userID string) (*User, error)
	listRoleGrants        func(ctx context.Context, f RoleGrantFilter, page Page) ([]RoleGrant, int64, error)
	grantRole             func(ctx context.Context, actor Actor, userID string, in GrantInput) (*RoleGrant, error)
	revokeRoleGrant       func(ctx context.Context, actor Actor, grantID, reason string) (*RoleGrant, error)
}

func (s *userStub) record(a Actor) { s.lastActor = &a }

func (s *userStub) AuthorizePlatformAdmin(ctx context.Context, userID string) error {
	if s.authorizeAdmin != nil {
		return s.authorizeAdmin(ctx, userID)
	}
	return nil
}

func (s *userStub) Login(ctx context.Context, in LoginInput) (*LoginResult, error) {
	if s.login != nil {
		return s.login(ctx, in)
	}
	return nil, apperr.Internal("login stub not configured")
}

func (s *userStub) ExchangeLoginCode(ctx context.Context, provider, appID, code string) (string, error) {
	if s.exchangeLoginCode != nil {
		return s.exchangeLoginCode(ctx, provider, appID, code)
	}
	return "", apperr.ChannelUnauthorized("渠道未配置")
}

func (s *userStub) GetAuthMe(ctx context.Context, userID string) (*AuthMe, error) {
	if s.getAuthMe != nil {
		return s.getAuthMe(ctx, userID)
	}
	return &AuthMe{User: User{ID: userID, Status: "active"}, Roles: []string{RoleCustomer}}, nil
}

func (s *userStub) ListIdentities(ctx context.Context, userID string) ([]UserIdentity, error) {
	if s.listIdentities != nil {
		return s.listIdentities(ctx, userID)
	}
	return []UserIdentity{}, nil
}

func (s *userStub) BindIdentity(ctx context.Context, actor Actor, userID string, in BindInput) (*UserIdentity, error) {
	s.record(actor)
	if s.bindIdentity != nil {
		return s.bindIdentity(ctx, actor, userID, in)
	}
	return &UserIdentity{ID: "01ID", UserID: userID, Provider: in.Provider, ExternalSubject: in.ExternalSubject}, nil
}

func (s *userStub) UnbindIdentity(ctx context.Context, actor Actor, userID, identityID string) error {
	s.record(actor)
	if s.unbindIdentity != nil {
		return s.unbindIdentity(ctx, actor, userID, identityID)
	}
	return nil
}

func (s *userStub) Logout(ctx context.Context, userID, sessionID string) error {
	if s.logout != nil {
		return s.logout(ctx, userID, sessionID)
	}
	return nil
}

func (s *userStub) FollowMerchant(ctx context.Context, actor Actor, userID, merchantID string) error {
	s.record(actor)
	if s.followMerchant != nil {
		return s.followMerchant(ctx, actor, userID, merchantID)
	}
	return nil
}

func (s *userStub) UnfollowMerchant(ctx context.Context, actor Actor, userID, merchantID string) error {
	s.record(actor)
	if s.unfollowMerchant != nil {
		return s.unfollowMerchant(ctx, actor, userID, merchantID)
	}
	return nil
}

func (s *userStub) ListFollows(ctx context.Context, userID string, page Page) ([]MerchantRef, int64, error) {
	if s.listFollows != nil {
		return s.listFollows(ctx, userID, page)
	}
	return []MerchantRef{}, 0, nil
}

func (s *userStub) GetMerchantProfile(ctx context.Context, userID string) (*MerchantRef, error) {
	if s.getMerchantProfile != nil {
		return s.getMerchantProfile(ctx, userID)
	}
	return &MerchantRef{ID: "01M", Name: "商户"}, nil
}

func (s *userStub) UpdateMerchantProfile(ctx context.Context, actor Actor, userID string, p MerchantProfilePatch) (*MerchantRef, error) {
	s.record(actor)
	if s.updateMerchantProfile != nil {
		return s.updateMerchantProfile(ctx, actor, userID, p)
	}
	return &MerchantRef{ID: "01M", Name: "商户"}, nil
}

func (s *userStub) ListMerchantStaff(ctx context.Context, userID string) ([]RoleGrant, error) {
	if s.listMerchantStaff != nil {
		return s.listMerchantStaff(ctx, userID)
	}
	return []RoleGrant{}, nil
}

func (s *userStub) AddMerchantStaff(ctx context.Context, actor Actor, userID string, in StaffInput) (*RoleGrant, error) {
	s.record(actor)
	if s.addMerchantStaff != nil {
		return s.addMerchantStaff(ctx, actor, userID, in)
	}
	return &RoleGrant{ID: "01G", UserID: "01STAFF", Role: in.Role, ScopeType: ScopeMerchant, ScopeID: "01M", Status: "active"}, nil
}

func (s *userStub) UpdateMerchantStaff(ctx context.Context, actor Actor, userID, grantID string, p StaffPatch) (*RoleGrant, error) {
	s.record(actor)
	if s.updateMerchantStaff != nil {
		return s.updateMerchantStaff(ctx, actor, userID, grantID, p)
	}
	return &RoleGrant{ID: grantID, UserID: "01STAFF", Role: RoleMerchantStaff, ScopeType: ScopeMerchant, ScopeID: "01M", Status: "active"}, nil
}

func (s *userStub) RemoveMerchantStaff(ctx context.Context, actor Actor, userID, grantID string) error {
	s.record(actor)
	if s.removeMerchantStaff != nil {
		return s.removeMerchantStaff(ctx, actor, userID, grantID)
	}
	return nil
}

func (s *userStub) ListUsers(ctx context.Context, q string, page Page) ([]User, int64, error) {
	if s.listUsers != nil {
		return s.listUsers(ctx, q, page)
	}
	return []User{}, 0, nil
}

func (s *userStub) FreezeUser(ctx context.Context, actor Actor, userID, reason string) (*User, error) {
	s.record(actor)
	if s.freezeUser != nil {
		return s.freezeUser(ctx, actor, userID, reason)
	}
	return &User{ID: userID, Status: "frozen"}, nil
}

func (s *userStub) UnfreezeUser(ctx context.Context, actor Actor, userID string) (*User, error) {
	s.record(actor)
	if s.unfreezeUser != nil {
		return s.unfreezeUser(ctx, actor, userID)
	}
	return &User{ID: userID, Status: "active"}, nil
}

func (s *userStub) ListRoleGrants(ctx context.Context, f RoleGrantFilter, page Page) ([]RoleGrant, int64, error) {
	if s.listRoleGrants != nil {
		return s.listRoleGrants(ctx, f, page)
	}
	return []RoleGrant{}, 0, nil
}

func (s *userStub) GrantRole(ctx context.Context, actor Actor, userID string, in GrantInput) (*RoleGrant, error) {
	s.record(actor)
	if s.grantRole != nil {
		return s.grantRole(ctx, actor, userID, in)
	}
	return &RoleGrant{ID: "01G", UserID: userID, Role: in.Role, ScopeType: in.ScopeType, ScopeID: in.ScopeID, Status: "active"}, nil
}

func (s *userStub) RevokeRoleGrant(ctx context.Context, actor Actor, grantID, reason string) (*RoleGrant, error) {
	s.record(actor)
	if s.revokeRoleGrant != nil {
		return s.revokeRoleGrant(ctx, actor, grantID, reason)
	}
	return &RoleGrant{ID: grantID, UserID: "01STAFF", Role: RoleMerchantStaff, ScopeType: ScopeMerchant, ScopeID: "01M", Status: "revoked"}, nil
}

func uNewCtx(method, target, body string, sess *httpapi.Session) (*gin.Context, *httptest.ResponseRecorder) {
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
	r.Header.Set("X-Request-Id", "req-user-test")
	c.Request = r
	c.Set("multica.request_id", "req-user-test")
	if sess != nil {
		c.Set("multica.session", sess)
	}
	return c, w
}

type uErrEnvelope struct {
	Error struct {
		Code      string          `json:"code"`
		Message   string          `json:"message"`
		RequestID string          `json:"request_id"`
		Details   json.RawMessage `json:"details"`
	} `json:"error"`
}

func uWantError(t *testing.T, w *httptest.ResponseRecorder, status int, code, msgContains string) uErrEnvelope {
	t.Helper()
	if w.Code != status {
		t.Fatalf("HTTP 状态 = %d，期望 %d；body=%s", w.Code, status, w.Body.String())
	}
	var env uErrEnvelope
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("错误响应不是合法 JSON: %v；body=%s", err, w.Body.String())
	}
	if env.Error.Code != code {
		t.Fatalf("错误码 = %q，期望 %q；body=%s", env.Error.Code, code, w.Body.String())
	}
	if msgContains != "" && !strings.Contains(env.Error.Message, msgContains) {
		t.Fatalf("错误消息 = %q，期望包含 %q", env.Error.Message, msgContains)
	}
	if env.Error.RequestID != "req-user-test" {
		t.Fatalf("request_id = %q，期望 req-user-test", env.Error.RequestID)
	}
	return env
}

func uDecode(t *testing.T, w *httptest.ResponseRecorder, dst any) {
	t.Helper()
	if err := json.Unmarshal(w.Body.Bytes(), dst); err != nil {
		t.Fatalf("响应不是合法 JSON: %v；body=%s", err, w.Body.String())
	}
}

type uPage struct {
	Items    []json.RawMessage `json:"items"`
	Page     int               `json:"page"`
	PageSize int               `json:"page_size"`
	Total    int               `json:"total"`
}

var (
	uCustomerSess = &httpapi.Session{UserID: "01USER", Roles: []string{RoleCustomer}, TokenID: "tok-user"}
	uMerchantSess = &httpapi.Session{UserID: "01OWNER", Roles: []string{RoleMerchantOwner}, TokenID: "tok-owner"}
	uAdminSess    = &httpapi.Session{UserID: "01ADMIN", Roles: []string{RolePlatformAdmin}, TokenID: "tok-admin"}
	uNoRoleSess   = &httpapi.Session{UserID: "01NOROLE", TokenID: "tok-norole"}
)

func TestUserRequireSession(t *testing.T) {
	t.Run("无会话 401", func(t *testing.T) {
		c, _ := uNewCtx(http.MethodGet, "/v1/auth/me", "", nil)
		_, appErr := requireSession(c)
		uAssertAppErr(t, appErr, apperr.CodeUnauthenticated, 401, "缺少认证令牌")
	})
	t.Run("空 userID 401", func(t *testing.T) {
		c, _ := uNewCtx(http.MethodGet, "/v1/auth/me", "", &httpapi.Session{})
		_, appErr := requireSession(c)
		uAssertAppErr(t, appErr, apperr.CodeUnauthenticated, 401, "")
	})
	t.Run("有效会话通过", func(t *testing.T) {
		c, _ := uNewCtx(http.MethodGet, "/v1/auth/me", "", uCustomerSess)
		sess, appErr := requireSession(c)
		if appErr != nil || sess.UserID != "01USER" {
			t.Fatalf("sess=%+v err=%v", sess, appErr)
		}
	})
}

func TestUserActorFrom(t *testing.T) {
	t.Run("空角色取会话首个角色", func(t *testing.T) {
		c, _ := uNewCtx(http.MethodGet, "/", "", uMerchantSess)
		a := actorFrom(c, uMerchantSess, "")
		if a.ID != "01OWNER" || a.Role != RoleMerchantOwner || a.RequestID != "req-user-test" {
			t.Fatalf("actor = %+v", a)
		}
	})
	t.Run("指定角色优先", func(t *testing.T) {
		c, _ := uNewCtx(http.MethodGet, "/", "", uCustomerSess)
		a := actorFrom(c, uCustomerSess, RolePlatformAdmin)
		if a.Role != RolePlatformAdmin || a.ID != "01USER" {
			t.Fatalf("actor = %+v", a)
		}
	})
	t.Run("会话无角色回退 customer", func(t *testing.T) {
		c, _ := uNewCtx(http.MethodGet, "/", "", uNoRoleSess)
		a := actorFrom(c, uNoRoleSess, "")
		if a.Role != RoleCustomer || a.ID != "01NOROLE" {
			t.Fatalf("actor = %+v", a)
		}
	})
}

func TestUserAdminHandlersAuthorization(t *testing.T) {
	stub := &userStub{authorizeAdmin: func(ctx context.Context, userID string) error {
		if userID == "01ADMIN" {
			return nil
		}
		return apperr.Forbidden("需要平台管理员权限")
	}}
	h := NewHandler(stub)
	cases := []struct {
		name string
		call func(c *gin.Context)
	}{
		{"GetAdminUsers", func(c *gin.Context) { h.GetAdminUsers(c, httpapi.GetAdminUsersParams{}) }},
		{"PostAdminUserFreeze", func(c *gin.Context) { h.PostAdminUserFreeze(c, "01OTHER") }},
		{"PostAdminUserUnfreeze", func(c *gin.Context) { h.PostAdminUserUnfreeze(c, "01OTHER") }},
		{"PostAdminUserGrant", func(c *gin.Context) { h.PostAdminUserGrant(c, "01OTHER") }},
		{"GetAdminRoleGrants", func(c *gin.Context) { h.GetAdminRoleGrants(c, httpapi.GetAdminRoleGrantsParams{}) }},
		{"PostAdminRoleGrants", func(c *gin.Context) { h.PostAdminRoleGrants(c) }},
		{"PostAdminRoleGrantRevoke", func(c *gin.Context) { h.PostAdminRoleGrantRevoke(c, "01G") }},
	}
	for _, tc := range cases {
		t.Run(tc.name+"/401", func(t *testing.T) {
			c, w := uNewCtx(http.MethodGet, "/v1/admin/x", "", nil)
			tc.call(c)
			uWantError(t, w, 401, apperr.CodeUnauthenticated, "缺少认证令牌")
		})
		t.Run(tc.name+"/403", func(t *testing.T) {
			c, w := uNewCtx(http.MethodGet, "/v1/admin/x", "", uCustomerSess)
			tc.call(c)
			uWantError(t, w, 403, apperr.CodeForbidden, "需要平台管理员权限")
		})
	}
}

func TestUserAuthHandlers(t *testing.T) {
	stub := &userStub{}
	h := NewHandler(stub)

	t.Run("GetAuthMe 未登录 401", func(t *testing.T) {
		c, w := uNewCtx(http.MethodGet, "/v1/auth/me", "", nil)
		h.GetAuthMe(c)
		uWantError(t, w, 401, apperr.CodeUnauthenticated, "缺少认证令牌")
	})

	t.Run("GetAuthMe 返回角色与商户上下文", func(t *testing.T) {
		stub.getAuthMe = func(ctx context.Context, userID string) (*AuthMe, error) {
			if userID != "01OWNER" {
				t.Errorf("userID = %q", userID)
			}
			return &AuthMe{
				User:        User{ID: userID, Status: "active"},
				Roles:       []string{RoleMerchantOwner},
				Permissions: []string{"merchant.profile.read"},
				MerchantContext: &MerchantContext{
					MerchantID: "01M", MerchantName: "商户", Role: RoleMerchantOwner, Permissions: []string{"merchant.profile.read"},
				},
			}, nil
		}
		c, w := uNewCtx(http.MethodGet, "/v1/auth/me", "", uMerchantSess)
		h.GetAuthMe(c)
		if w.Code != 200 {
			t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
		}
		var out httpapi.AuthMeResponse
		uDecode(t, w, &out)
		if out.User.Id != "01OWNER" || len(out.Roles) != 1 || out.Roles[0] != httpapi.AuthMeResponseRoles(RoleMerchantOwner) {
			t.Fatalf("body = %s", w.Body.String())
		}
		if out.MerchantContext == nil {
			t.Fatalf("merchant_context 缺失: %s", w.Body.String())
		}
	})

	t.Run("Logout 传递会话 token ID", func(t *testing.T) {
		var gotUser, gotSess string
		stub.logout = func(ctx context.Context, userID, sessionID string) error {
			gotUser, gotSess = userID, sessionID
			return nil
		}
		c, w := uNewCtx(http.MethodPost, "/v1/auth/logout", "", uCustomerSess)
		h.PostAuthLogout(c)
		c.Writer.WriteHeaderNow()
		if w.Code != 204 || gotUser != "01USER" || gotSess != "tok-user" {
			t.Fatalf("status=%d user=%q sess=%q", w.Code, gotUser, gotSess)
		}
	})

	t.Run("Identities 列表与解绑", func(t *testing.T) {
		stub.listIdentities = func(ctx context.Context, userID string) ([]UserIdentity, error) {
			return []UserIdentity{{ID: "01ID", UserID: userID, Provider: "password", AppID: "app", ExternalSubject: "13800000000"}}, nil
		}
		c, w := uNewCtx(http.MethodGet, "/v1/auth/identities", "", uCustomerSess)
		h.GetAuthIdentities(c)
		if w.Code != 200 {
			t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
		}
		var list []httpapi.UserIdentity
		uDecode(t, w, &list)
		if len(list) != 1 || list[0].Provider != "password" || list[0].ProviderUid != "13800000000" {
			t.Fatalf("body = %s", w.Body.String())
		}

		var gotActor Actor
		var gotUserID, gotIdentityID string
		stub.unbindIdentity = func(ctx context.Context, actor Actor, userID, identityID string) error {
			gotActor, gotUserID, gotIdentityID = actor, userID, identityID
			return nil
		}
		c, w = uNewCtx(http.MethodDelete, "/v1/auth/identities/01ID", "", uCustomerSess)
		h.DeleteAuthIdentity(c, "01ID")
		c.Writer.WriteHeaderNow()
		if w.Code != 204 || gotUserID != "01USER" || gotIdentityID != "01ID" || gotActor.Role != RoleCustomer {
			t.Fatalf("status=%d actor=%+v user=%q id=%q", w.Code, gotActor, gotUserID, gotIdentityID)
		}
	})

	t.Run("PostAuthBind 需要显式确认", func(t *testing.T) {
		c, w := uNewCtx(http.MethodPost, "/v1/auth/bind", `{"provider":"phone","phone":"13800000000"}`, uCustomerSess)
		h.PostAuthBind(c)
		env := uWantError(t, w, 400, apperr.CodeValidationFailed, "绑定身份需用户显式确认")
		if !strings.Contains(string(env.Error.Details), `"confirm_merge"`) {
			t.Fatalf("details = %s", env.Error.Details)
		}
	})

	t.Run("PostAuthBind 手机号缺失", func(t *testing.T) {
		c, w := uNewCtx(http.MethodPost, "/v1/auth/bind", `{"provider":"phone","phone":"  ","confirm_merge":true}`, uCustomerSess)
		h.PostAuthBind(c)
		env := uWantError(t, w, 400, apperr.CodeValidationFailed, "手机号不能为空")
		if !strings.Contains(string(env.Error.Details), `"phone"`) {
			t.Fatalf("details = %s", env.Error.Details)
		}
	})

	t.Run("PostAuthBind 微信缺参校验", func(t *testing.T) {
		for _, p := range []string{"wechat_miniapp", "wechat_oa"} {
			c, w := uNewCtx(http.MethodPost, "/v1/auth/bind", `{"provider":"`+p+`","confirm_merge":true}`, uCustomerSess)
			h.PostAuthBind(c)
			env := uWantError(t, w, 400, apperr.CodeValidationFailed, "绑定参数不完整")
			if !strings.Contains(string(env.Error.Details), `"app_id"`) || !strings.Contains(string(env.Error.Details), `"code"`) {
				t.Fatalf("provider=%s details=%s", p, env.Error.Details)
			}
		}
	})

	t.Run("PostAuthBind 微信渠道未授权 503", func(t *testing.T) {
		stub.exchangeLoginCode = func(ctx context.Context, provider, appID, code string) (string, error) {
			return "", apperr.ChannelUnauthorized("身份验证失败")
		}
		defer func() { stub.exchangeLoginCode = nil }()
		c, w := uNewCtx(http.MethodPost, "/v1/auth/bind", `{"provider":"wechat_miniapp","app_id":"wx-app","code":"c1","confirm_merge":true}`, uCustomerSess)
		h.PostAuthBind(c)
		uWantError(t, w, 503, apperr.CodeChannelUnauthorized, "身份验证失败")
	})

	t.Run("PostAuthBind 微信换取身份并绑定", func(t *testing.T) {
		var gotProvider, gotAppID, gotCode string
		var gotIn BindInput
		var gotUserID string
		stub.exchangeLoginCode = func(ctx context.Context, provider, appID, code string) (string, error) {
			gotProvider, gotAppID, gotCode = provider, appID, code
			return "openid-123", nil
		}
		stub.bindIdentity = func(ctx context.Context, actor Actor, userID string, in BindInput) (*UserIdentity, error) {
			gotUserID, gotIn = userID, in
			return &UserIdentity{ID: "01WX", UserID: userID, Provider: in.Provider, AppID: in.AppID, ExternalSubject: in.ExternalSubject}, nil
		}
		defer func() {
			stub.exchangeLoginCode = nil
			stub.bindIdentity = nil
		}()
		c, w := uNewCtx(http.MethodPost, "/v1/auth/bind", `{"provider":"wechat_oa","app_id":" wx-app ","code":" code-1 ","confirm_merge":true}`, uCustomerSess)
		h.PostAuthBind(c)
		if w.Code != 200 {
			t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
		}
		if gotProvider != "wechat_oa" || gotAppID != "wx-app" || gotCode != "code-1" {
			t.Fatalf("exchange args provider=%q app=%q code=%q", gotProvider, gotAppID, gotCode)
		}
		if gotUserID != "01USER" || gotIn.Provider != "wechat_oa" || gotIn.AppID != "wx-app" || gotIn.ExternalSubject != "openid-123" || !gotIn.ConfirmMerge {
			t.Fatalf("user=%q in=%+v", gotUserID, gotIn)
		}
		var out httpapi.UserIdentity
		uDecode(t, w, &out)
		if out.Id != "01WX" || out.Provider != "wechat_oa" || out.ProviderUid != "openid-123" {
			t.Fatalf("body = %s", w.Body.String())
		}
	})

	t.Run("PostAuthBind 不支持的提供方", func(t *testing.T) {
		c, w := uNewCtx(http.MethodPost, "/v1/auth/bind", `{"provider":"github","confirm_merge":true}`, uCustomerSess)
		h.PostAuthBind(c)
		uWantError(t, w, 400, apperr.CodeValidationFailed, "不支持的身份提供方")
	})

	t.Run("PostAuthBind 手机号绑定成功", func(t *testing.T) {
		var gotIn BindInput
		var gotUserID string
		var gotActor Actor
		stub.bindIdentity = func(ctx context.Context, actor Actor, userID string, in BindInput) (*UserIdentity, error) {
			gotActor, gotUserID, gotIn = actor, userID, in
			return &UserIdentity{ID: "01ID", UserID: userID, Provider: "phone", ExternalSubject: in.ExternalSubject}, nil
		}
		c, w := uNewCtx(http.MethodPost, "/v1/auth/bind", `{"provider":"phone","phone":" 13800000000 ","confirm_merge":true}`, uCustomerSess)
		h.PostAuthBind(c)
		if w.Code != 200 {
			t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
		}
		if gotUserID != "01USER" || gotIn.Provider != "phone" || gotIn.ExternalSubject != "13800000000" || !gotIn.ConfirmMerge || gotActor.Role != RoleCustomer {
			t.Fatalf("actor=%+v user=%q in=%+v", gotActor, gotUserID, gotIn)
		}
		var out httpapi.UserIdentity
		uDecode(t, w, &out)
		if out.Id != "01ID" || out.Provider != "phone" || out.ProviderUid != "13800000000" {
			t.Fatalf("body = %s", w.Body.String())
		}
	})
}

func TestUserFollowAndMerchantProfileHandlers(t *testing.T) {
	stub := &userStub{}
	h := NewHandler(stub)

	t.Run("关注与取消关注", func(t *testing.T) {
		var gotActor Actor
		var gotUser, gotMerchant string
		stub.followMerchant = func(ctx context.Context, actor Actor, userID, merchantID string) error {
			gotActor, gotUser, gotMerchant = actor, userID, merchantID
			return nil
		}
		c, w := uNewCtx(http.MethodPost, "/v1/merchants/01M/follow", "", uCustomerSess)
		h.PostMerchantFollow(c, "01M")
		if w.Code != 200 || gotActor.Role != RoleCustomer || gotUser != "01USER" || gotMerchant != "01M" {
			t.Fatalf("status=%d actor=%+v user=%q merchant=%q", w.Code, gotActor, gotUser, gotMerchant)
		}
		var out httpapi.FollowState
		uDecode(t, w, &out)
		if !out.Following || out.MerchantId != "01M" {
			t.Fatalf("body = %s", w.Body.String())
		}

		stub.unfollowMerchant = func(ctx context.Context, actor Actor, userID, merchantID string) error {
			gotUser, gotMerchant = userID, merchantID
			return nil
		}
		c, w = uNewCtx(http.MethodDelete, "/v1/merchants/01M/follow", "", uCustomerSess)
		h.DeleteMerchantFollow(c, "01M")
		c.Writer.WriteHeaderNow()
		if w.Code != 204 || gotUser != "01USER" || gotMerchant != "01M" {
			t.Fatalf("status=%d user=%q merchant=%q", w.Code, gotUser, gotMerchant)
		}
	})

	t.Run("关注列表分页", func(t *testing.T) {
		stub.listFollows = func(ctx context.Context, userID string, page Page) ([]MerchantRef, int64, error) {
			if userID != "01USER" || page.Page != 1 || page.PageSize != 20 {
				t.Errorf("user=%q page=%+v", userID, page)
			}
			return []MerchantRef{{ID: "01M", Name: "商户", Status: "active"}}, 1, nil
		}
		c, w := uNewCtx(http.MethodGet, "/v1/users/me/follows", "", uCustomerSess)
		h.GetUsersMeFollows(c, httpapi.GetUsersMeFollowsParams{})
		if w.Code != 200 {
			t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
		}
		var pg uPage
		uDecode(t, w, &pg)
		if pg.Total != 1 || len(pg.Items) != 1 || pg.Page != 1 || pg.PageSize != 20 {
			t.Fatalf("body = %s", w.Body.String())
		}
	})

	t.Run("商户资料读取", func(t *testing.T) {
		stub.getMerchantProfile = func(ctx context.Context, userID string) (*MerchantRef, error) {
			return &MerchantRef{ID: "01M", Name: "夜宵店", Status: "active"}, nil
		}
		c, w := uNewCtx(http.MethodGet, "/v1/merchant/profile", "", uMerchantSess)
		h.GetMerchantProfile(c)
		if w.Code != 200 {
			t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
		}
		var out httpapi.Merchant
		uDecode(t, w, &out)
		if out.Id != "01M" || out.Name != "夜宵店" {
			t.Fatalf("body = %s", w.Body.String())
		}
	})

	t.Run("商户资料更新拒绝归属和状态字段", func(t *testing.T) {
		for _, key := range []string{"id", "platform_id", "city_id", "owner_user_id", "agent_id", "status", "created_at", "updated_at"} {
			c, w := uNewCtx(http.MethodPatch, "/v1/merchant/profile", `{"`+key+`":"x"}`, uMerchantSess)
			h.PatchMerchantProfile(c)
			env := uWantError(t, w, 400, apperr.CodeValidationFailed, "不允许修改商户归属或状态字段")
			if !strings.Contains(string(env.Error.Details), key) {
				t.Fatalf("key %s details = %s", key, env.Error.Details)
			}
		}
	})

	t.Run("商户资料更新 name 为 null 报错", func(t *testing.T) {
		c, w := uNewCtx(http.MethodPatch, "/v1/merchant/profile", `{"name":null}`, uMerchantSess)
		h.PatchMerchantProfile(c)
		uWantError(t, w, 400, apperr.CodeValidationFailed, "name 不能为空")
	})

	t.Run("商户资料更新空对象报错", func(t *testing.T) {
		c, w := uNewCtx(http.MethodPatch, "/v1/merchant/profile", `{}`, uMerchantSess)
		h.PatchMerchantProfile(c)
		uWantError(t, w, 400, apperr.CodeValidationFailed, "至少提供一个可修改的资料字段")
	})

	t.Run("商户资料更新成功并透传 patch", func(t *testing.T) {
		var gotPatch MerchantProfilePatch
		var gotActor Actor
		stub.updateMerchantProfile = func(ctx context.Context, actor Actor, userID string, p MerchantProfilePatch) (*MerchantRef, error) {
			gotActor, gotPatch = actor, p
			return &MerchantRef{ID: "01M", Name: p.Name, Status: "active"}, nil
		}
		c, w := uNewCtx(http.MethodPatch, "/v1/merchant/profile", `{"name":"新店名","category":"烧烤","lat":31.2,"lng":null}`, uMerchantSess)
		h.PatchMerchantProfile(c)
		if w.Code != 200 {
			t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
		}
		if gotActor.Role != RoleMerchantOwner || !gotPatch.SetName || gotPatch.Name != "新店名" || !gotPatch.SetCategory || gotPatch.Category == nil || *gotPatch.Category != "烧烤" {
			t.Fatalf("actor=%+v patch=%+v", gotActor, gotPatch)
		}
		if !gotPatch.SetLat || gotPatch.Lat == nil || *gotPatch.Lat != 31.2 || !gotPatch.SetLng || gotPatch.Lng != nil {
			t.Fatalf("lat/lng patch=%+v", gotPatch)
		}
	})
}

func uGrant(id, role, scopeType, scopeID, status string) RoleGrant {
	return RoleGrant{ID: id, UserID: "01STAFF", Role: role, ScopeType: scopeType, ScopeID: scopeID, Status: status}
}

func TestUserMerchantStaffHandlers(t *testing.T) {
	stub := &userStub{}
	h := NewHandler(stub)

	t.Run("员工列表", func(t *testing.T) {
		stub.listMerchantStaff = func(ctx context.Context, userID string) ([]RoleGrant, error) {
			if userID != "01OWNER" {
				t.Errorf("userID = %q", userID)
			}
			g := uGrant("01G", RoleMerchantStaff, ScopeMerchant, "01M", "active")
			g.PermissionsJSON = []byte(`["order.read"]`)
			return []RoleGrant{g}, nil
		}
		c, w := uNewCtx(http.MethodGet, "/v1/merchant/staff", "", uMerchantSess)
		h.GetMerchantStaff(c)
		if w.Code != 200 {
			t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
		}
		var list []httpapi.RoleGrant
		uDecode(t, w, &list)
		if len(list) != 1 || list[0].Id != "01G" || list[0].Role != RoleMerchantStaff {
			t.Fatalf("body = %s", w.Body.String())
		}
	})

	t.Run("新增员工", func(t *testing.T) {
		var gotIn StaffInput
		var gotUserID string
		stub.addMerchantStaff = func(ctx context.Context, actor Actor, userID string, in StaffInput) (*RoleGrant, error) {
			gotIn, gotUserID = in, userID
			return &RoleGrant{ID: "01G", UserID: "01STAFF", Role: in.Role, ScopeType: ScopeMerchant, ScopeID: "01M", Status: "active", PermissionsJSON: []byte(`["order.read"]`)}, nil
		}
		c, w := uNewCtx(http.MethodPost, "/v1/merchant/staff",
			`{"phone":"13800000000","role":"merchant_staff","permissions":["order.read"],"reason":"新员工"}`, uMerchantSess)
		h.PostMerchantStaff(c)
		if w.Code != 200 {
			t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
		}
		if gotUserID != "01OWNER" || gotIn.Phone != "13800000000" || gotIn.Role != RoleMerchantStaff || !gotIn.PermissionsSet || len(gotIn.Permissions) != 1 || gotIn.Permissions[0] != "order.read" || gotIn.Reason != "新员工" {
			t.Fatalf("user=%q in=%+v", gotUserID, gotIn)
		}
		var out httpapi.RoleGrant
		uDecode(t, w, &out)
		if out.Id != "01G" || out.Role != RoleMerchantStaff {
			t.Fatalf("body = %s", w.Body.String())
		}
	})

	t.Run("更新员工拒绝归属字段", func(t *testing.T) {
		for _, key := range []string{"id", "user_id", "role", "scope_type", "scope_id", "status"} {
			c, w := uNewCtx(http.MethodPatch, "/v1/merchant/staff/01G", `{"`+key+`":"x"}`, uMerchantSess)
			h.PatchMerchantStaff(c, "01G")
			env := uWantError(t, w, 400, apperr.CodeValidationFailed, "不允许通过该接口修改授权归属字段")
			if !strings.Contains(string(env.Error.Details), key) {
				t.Fatalf("key %s details = %s", key, env.Error.Details)
			}
		}
	})

	t.Run("更新员工权限与原因", func(t *testing.T) {
		var gotPatch StaffPatch
		var gotGrantID string
		stub.updateMerchantStaff = func(ctx context.Context, actor Actor, userID, grantID string, p StaffPatch) (*RoleGrant, error) {
			gotGrantID, gotPatch = grantID, p
			return &RoleGrant{ID: grantID, UserID: "01STAFF", Role: RoleMerchantStaff, ScopeType: ScopeMerchant, ScopeID: "01M", Status: "active", PermissionsJSON: []byte(`["order.write"]`)}, nil
		}
		c, w := uNewCtx(http.MethodPatch, "/v1/merchant/staff/01G", `{"permissions":["order.write"],"reason":"调岗"}`, uMerchantSess)
		h.PatchMerchantStaff(c, "01G")
		if w.Code != 200 {
			t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
		}
		if gotGrantID != "01G" || !gotPatch.PermissionsSet || len(gotPatch.Permissions) != 1 || gotPatch.Permissions[0] != "order.write" || gotPatch.Reason != "调岗" {
			t.Fatalf("grant=%q patch=%+v", gotGrantID, gotPatch)
		}
	})

	t.Run("删除员工返回 204", func(t *testing.T) {
		var called bool
		stub.removeMerchantStaff = func(ctx context.Context, actor Actor, userID, grantID string) error {
			called = true
			if grantID != "01G" {
				t.Errorf("grantID = %q", grantID)
			}
			return nil
		}
		c, w := uNewCtx(http.MethodDelete, "/v1/merchant/staff/01G", "", uMerchantSess)
		h.DeleteMerchantStaff(c, "01G")
		c.Writer.WriteHeaderNow()
		if w.Code != 204 || !called {
			t.Fatalf("status=%d called=%v", w.Code, called)
		}
	})
}

func TestUserAdminUserHandlers(t *testing.T) {
	stub := &userStub{}
	h := NewHandler(stub)

	t.Run("用户列表搜索与分页", func(t *testing.T) {
		stub.listUsers = func(ctx context.Context, q string, page Page) ([]User, int64, error) {
			if q != "138" || page.Page != 3 || page.PageSize != 5 {
				t.Errorf("q=%q page=%+v", q, page)
			}
			return []User{{ID: "01USER", Status: "active"}}, 1, nil
		}
		c, w := uNewCtx(http.MethodGet, "/v1/admin/users", "", uAdminSess)
		h.GetAdminUsers(c, httpapi.GetAdminUsersParams{Q: strPtr("138"), Page: intPtr(3), PageSize: intPtr(5)})
		if w.Code != 200 {
			t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
		}
		var pg uPage
		uDecode(t, w, &pg)
		if pg.Total != 1 || len(pg.Items) != 1 || pg.Page != 3 || pg.PageSize != 5 {
			t.Fatalf("body = %s", w.Body.String())
		}
	})

	t.Run("用户列表分页参数非法 400", func(t *testing.T) {
		c, w := uNewCtx(http.MethodGet, "/v1/admin/users", "", uAdminSess)
		h.GetAdminUsers(c, httpapi.GetAdminUsersParams{Page: intPtr(0), PageSize: intPtr(200)})
		uWantError(t, w, 400, apperr.CodeValidationFailed, "分页参数校验失败")
	})

	t.Run("冻结与解冻", func(t *testing.T) {
		var gotActor Actor
		var gotReason string
		stub.freezeUser = func(ctx context.Context, actor Actor, userID, reason string) (*User, error) {
			gotActor, gotReason = actor, reason
			return &User{ID: userID, Status: "frozen"}, nil
		}
		c, w := uNewCtx(http.MethodPost, "/v1/admin/users/01USER/freeze", `{"reason":"违规"}`, uAdminSess)
		h.PostAdminUserFreeze(c, "01USER")
		if w.Code != 200 || gotReason != "违规" || gotActor.Role != RolePlatformAdmin || gotActor.ID != "01ADMIN" {
			t.Fatalf("status=%d actor=%+v reason=%q", w.Code, gotActor, gotReason)
		}
		var out httpapi.UserSummary
		uDecode(t, w, &out)
		if out.Id != "01USER" || out.Status != "frozen" {
			t.Fatalf("body = %s", w.Body.String())
		}

		stub.unfreezeUser = func(ctx context.Context, actor Actor, userID string) (*User, error) {
			return &User{ID: userID, Status: "active"}, nil
		}
		c, w = uNewCtx(http.MethodPost, "/v1/admin/users/01USER/unfreeze", "", uAdminSess)
		h.PostAdminUserUnfreeze(c, "01USER")
		if w.Code != 200 {
			t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
		}
		var out2 httpapi.UserSummary
		uDecode(t, w, &out2)
		if out2.Status != "active" {
			t.Fatalf("body = %s", w.Body.String())
		}
	})
}

func TestUserAdminGrantHandlers(t *testing.T) {
	stub := &userStub{}
	h := NewHandler(stub)

	t.Run("用户授予角色 user_id 不一致 400", func(t *testing.T) {
		c, w := uNewCtx(http.MethodPost, "/v1/admin/users/01USER/grants",
			`{"user_id":"01OTHER","role":"merchant_owner","scope_type":"merchant","scope_id":"01M"}`, uAdminSess)
		h.PostAdminUserGrant(c, "01USER")
		uWantError(t, w, 400, apperr.CodeValidationFailed, "请求体 user_id 与路径不一致")
	})

	t.Run("用户授予角色缺少 role", func(t *testing.T) {
		c, w := uNewCtx(http.MethodPost, "/v1/admin/users/01USER/grants", `{"scope_type":"merchant","scope_id":"01M"}`, uAdminSess)
		h.PostAdminUserGrant(c, "01USER")
		env := uWantError(t, w, 400, apperr.CodeValidationFailed, "role 必填")
		if !strings.Contains(string(env.Error.Details), `"role"`) {
			t.Fatalf("details = %s", env.Error.Details)
		}
	})

	t.Run("用户授予角色缺少 scope_type", func(t *testing.T) {
		c, w := uNewCtx(http.MethodPost, "/v1/admin/users/01USER/grants", `{"role":"merchant_owner"}`, uAdminSess)
		h.PostAdminUserGrant(c, "01USER")
		env := uWantError(t, w, 400, apperr.CodeValidationFailed, "scope_type 必填")
		if !strings.Contains(string(env.Error.Details), `"scope_type"`) {
			t.Fatalf("details = %s", env.Error.Details)
		}
	})

	t.Run("用户授予角色成功", func(t *testing.T) {
		var gotInput GrantInput
		var gotUserID string
		var gotActor Actor
		stub.grantRole = func(ctx context.Context, actor Actor, userID string, in GrantInput) (*RoleGrant, error) {
			gotActor, gotUserID, gotInput = actor, userID, in
			return &RoleGrant{ID: "01G", UserID: userID, Role: in.Role, ScopeType: in.ScopeType, ScopeID: in.ScopeID, Status: "active", Reason: &in.Reason}, nil
		}
		c, w := uNewCtx(http.MethodPost, "/v1/admin/users/01USER/grants",
			`{"user_id":"01USER","role":"city_operator","scope_type":"city","scope_id":"01CITY","reason":"任命"}`, uAdminSess)
		h.PostAdminUserGrant(c, "01USER")
		if w.Code != 200 {
			t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
		}
		if gotUserID != "01USER" || gotInput.Role != "city_operator" || gotInput.ScopeType != "city" || gotInput.ScopeID != "01CITY" || gotInput.Reason != "任命" || gotActor.Role != RolePlatformAdmin {
			t.Fatalf("actor=%+v user=%q input=%+v", gotActor, gotUserID, gotInput)
		}
		var out httpapi.RoleGrant
		uDecode(t, w, &out)
		if out.Id != "01G" || out.Role != "city_operator" || out.ScopeId == nil || *out.ScopeId != "01CITY" {
			t.Fatalf("body = %s", w.Body.String())
		}
	})

	t.Run("平台授予角色缺少 user_id", func(t *testing.T) {
		c, w := uNewCtx(http.MethodPost, "/v1/admin/role-grants", `{"role":"city_agent","scope_type":"city","scope_id":"01CITY"}`, uAdminSess)
		h.PostAdminRoleGrants(c)
		env := uWantError(t, w, 400, apperr.CodeValidationFailed, "user_id 必填")
		if !strings.Contains(string(env.Error.Details), `"user_id"`) {
			t.Fatalf("details = %s", env.Error.Details)
		}
	})

	t.Run("平台授予角色成功返回 201", func(t *testing.T) {
		var gotUserID string
		var gotInput GrantInput
		stub.grantRole = func(ctx context.Context, actor Actor, userID string, in GrantInput) (*RoleGrant, error) {
			gotUserID, gotInput = userID, in
			return &RoleGrant{ID: "01G", UserID: userID, Role: in.Role, ScopeType: in.ScopeType, ScopeID: in.ScopeID, Status: "active"}, nil
		}
		c, w := uNewCtx(http.MethodPost, "/v1/admin/role-grants",
			`{"user_id":" 01USER ","role":"platform_admin","scope_type":"platform","scope_id":"01PLATFORM"}`, uAdminSess)
		h.PostAdminRoleGrants(c)
		if w.Code != 201 {
			t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
		}
		if gotUserID != "01USER" || gotInput.Role != "platform_admin" || gotInput.ScopeType != "platform" {
			t.Fatalf("user=%q input=%+v", gotUserID, gotInput)
		}
	})

	t.Run("角色授权列表过滤", func(t *testing.T) {
		stub.listRoleGrants = func(ctx context.Context, f RoleGrantFilter, page Page) ([]RoleGrant, int64, error) {
			if f.UserID == nil || *f.UserID != "01USER" || f.ScopeType == nil || *f.ScopeType != "merchant" {
				t.Errorf("filter = %+v", f)
			}
			return []RoleGrant{uGrant("01G", RoleMerchantOwner, ScopeMerchant, "01M", "active")}, 1, nil
		}
		c, w := uNewCtx(http.MethodGet, "/v1/admin/role-grants", "", uAdminSess)
		h.GetAdminRoleGrants(c, httpapi.GetAdminRoleGrantsParams{UserId: strPtr("01USER"), ScopeType: strPtr("merchant")})
		if w.Code != 200 {
			t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
		}
		var pg uPage
		uDecode(t, w, &pg)
		if pg.Total != 1 || len(pg.Items) != 1 {
			t.Fatalf("body = %s", w.Body.String())
		}
	})

	t.Run("撤销角色授权", func(t *testing.T) {
		var gotGrantID, gotReason string
		stub.revokeRoleGrant = func(ctx context.Context, actor Actor, grantID, reason string) (*RoleGrant, error) {
			gotGrantID, gotReason = grantID, reason
			g := uGrant(grantID, RoleMerchantStaff, ScopeMerchant, "01M", "revoked")
			return &g, nil
		}
		c, w := uNewCtx(http.MethodPost, "/v1/admin/role-grants/01G/revoke", `{"reason":"离职"}`, uAdminSess)
		h.PostAdminRoleGrantRevoke(c, "01G")
		if w.Code != 200 || gotGrantID != "01G" || gotReason != "离职" {
			t.Fatalf("status=%d grantID=%q reason=%q", w.Code, gotGrantID, gotReason)
		}
		var out httpapi.RoleGrant
		uDecode(t, w, &out)
		if out.Status != "revoked" {
			t.Fatalf("body = %s", w.Body.String())
		}
	})

	t.Run("grantInputFromBody 校验", func(t *testing.T) {
		c, _ := uNewCtx(http.MethodPost, "/", `{}`, uAdminSess)
		body, appErr := httpapi.BindObjectBody(c)
		if appErr != nil {
			t.Fatalf("bind err: %v", appErr)
		}
		_, appErr = grantInputFromBody(body)
		uAssertAppErr(t, appErr, apperr.CodeValidationFailed, 400, "role 必填")
	})

}

func intPtr(v int) *int { return &v }
