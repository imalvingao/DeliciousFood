package httpapi

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
)

func TestProtectedRouteRequiresToken(t *testing.T) {
	r, _ := newTestRouter(t, nil)
	w := serve(r, http.MethodGet, "/v1/auth/me", "", nil)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401; body=%s", w.Code, w.Body.String())
	}
	env := decodeError(t, w)
	if env.Error.Code != apperr.CodeUnauthenticated {
		t.Errorf("code = %s, want UNAUTHENTICATED", env.Error.Code)
	}
}

func TestInvalidAuthorizationHeaderReturns401(t *testing.T) {
	r, _ := newTestRouter(t, nil)
	cases := []struct {
		name   string
		header string
	}{
		{"wrong scheme", "Basic abc"},
		{"missing token", "Bearer"},
		{"extra fields", "Bearer a b"},
		{"blank", "   "},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := serve(r, http.MethodGet, "/v1/auth/me", "", map[string]string{"Authorization": tc.header})
			if w.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401", w.Code)
			}
			if env := decodeError(t, w); env.Error.Code != apperr.CodeUnauthenticated {
				t.Errorf("code = %s", env.Error.Code)
			}
		})
	}
}

func TestPlaceholderResolverRejectsAnyToken(t *testing.T) {
	r, _ := newTestRouter(t, nil)
	w := serve(r, http.MethodGet, "/v1/auth/me", "", map[string]string{"Authorization": "Bearer some-token"})
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", w.Code)
	}
	if env := decodeError(t, w); env.Error.Code != apperr.CodeUnauthenticated {
		t.Errorf("code = %s", env.Error.Code)
	}
}

func TestPublicRouteSkipsAuth(t *testing.T) {
	r, _ := newTestRouter(t, nil)
	// 公开但 T02 为占位的接口：无令牌应直接进入处理器 → 501 NOT_IMPLEMENTED
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/v1/cities"},
		{http.MethodGet, "/v1/merchants/m1/today"},
		{http.MethodGet, "/v1/channels"},
		{http.MethodPost, "/v1/auth/login"},
	} {
		w := serve(r, tc.method, tc.path, "", nil)
		if w.Code != http.StatusNotImplemented {
			t.Errorf("%s %s: status = %d, want 501 (public route should not require auth)", tc.method, tc.path, w.Code)
		}
		if env := decodeError(t, w); env.Error.Code != apperr.CodeNotImplemented {
			t.Errorf("%s %s: code = %s", tc.method, tc.path, env.Error.Code)
		}
	}
}

func TestAuthenticatedProtectedRouteReachesPlaceholder(t *testing.T) {
	r, buf := newTestRouter(t, func(d *Deps) {
		d.Auth = stubSessionResolver(map[string]*Session{
			"tok-1": {UserID: "user-1234567890", Roles: []string{"merchant_owner"}},
		})
	})
	w := serve(r, http.MethodPost, "/v1/merchant/sessions/copy", "", map[string]string{"Authorization": "Bearer tok-1"})
	if w.Code != http.StatusNotImplemented {
		t.Fatalf("status = %d, want 501; body=%s", w.Code, w.Body.String())
	}
	if env := decodeError(t, w); env.Error.Code != apperr.CodeNotImplemented {
		t.Errorf("code = %s", env.Error.Code)
	}
	// 访问日志必须包含 request_id 与哈希后的 user_id（不得出现明文 user_id）
	logs := buf.String()
	if !containsAll(logs, `"request_id"`, `"user_id":"`+HashUserID("user-1234567890")+`"`) {
		t.Errorf("log missing request_id/hashed user_id: %s", logs)
	}
	if containsAll(logs, "user-1234567890") {
		t.Errorf("log must not contain raw user_id: %s", logs)
	}
	if containsAll(logs, "tok-1") {
		t.Errorf("log must not contain bearer token: %s", logs)
	}
}

func TestResolverInternalErrorReturns500WithoutLeak(t *testing.T) {
	r, _ := newTestRouter(t, func(d *Deps) {
		d.Auth = TokenResolverFunc(func(_ context.Context, _ string) (*Session, error) {
			return nil, errors.New("db connection refused: secret-dsn")
		})
	})
	w := serve(r, http.MethodGet, "/v1/auth/me", "", map[string]string{"Authorization": "Bearer tok"})
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", w.Code)
	}
	env := decodeError(t, w)
	if env.Error.Code != apperr.CodeInternalError {
		t.Errorf("code = %s", env.Error.Code)
	}
	if containsAll(env.Error.Message, "secret-dsn") {
		t.Errorf("internal error leaked: %s", env.Error.Message)
	}
}

func TestRequireRoles(t *testing.T) {
	gin.SetMode(gin.TestMode)
	newEngine := func(sess *Session) *gin.Engine {
		e := gin.New()
		e.Use(RequestID())
		e.Use(func(c *gin.Context) {
			if sess != nil {
				c.Set(ctxSession, sess)
			}
			c.Next()
		})
		e.GET("/admin", RequireRoles("platform_admin"), func(c *gin.Context) {
			c.JSON(http.StatusOK, gin.H{"ok": true})
		})
		e.GET("/merchant", RequireRole("merchant_owner", "merchant_staff"), func(c *gin.Context) {
			c.JSON(http.StatusOK, gin.H{"ok": true})
		})
		return e
	}

	// 无会话 → 401
	w := serve(newEngine(nil), http.MethodGet, "/admin", "", nil)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("no session: status = %d, want 401", w.Code)
	}
	if env := decodeError(t, w); env.Error.Code != apperr.CodeUnauthenticated {
		t.Errorf("no session: code = %s", env.Error.Code)
	}

	// 角色不符 → 403
	w = serve(newEngine(&Session{UserID: "u1", Roles: []string{"customer"}}), http.MethodGet, "/admin", "", nil)
	if w.Code != http.StatusForbidden {
		t.Errorf("wrong role: status = %d, want 403", w.Code)
	}
	if env := decodeError(t, w); env.Error.Code != apperr.CodeForbidden {
		t.Errorf("wrong role: code = %s", env.Error.Code)
	}

	// 多角色任一匹配 → 200
	w = serve(newEngine(&Session{UserID: "u1", Roles: []string{"merchant_staff"}}), http.MethodGet, "/merchant", "", nil)
	if w.Code != http.StatusOK {
		t.Errorf("merchant_staff: status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	if env := decodeError(t, serve(newEngine(nil), http.MethodGet, "/merchant", "", nil)); env.Error.Code != apperr.CodeUnauthenticated {
		t.Errorf("merchant no session: code = %s", env.Error.Code)
	}
}

func TestBearerTokenParsing(t *testing.T) {
	cases := []struct {
		header string
		want   string
		ok     bool
	}{
		{"Bearer abc", "abc", true},
		{"bearer abc", "abc", true},
		{"BEARER   abc  ", "abc", true},
		{"Bearer", "", false},
		{"Basic abc", "", false},
		{"Bearer a b", "", false},
		{"", "", false},
	}
	for _, tc := range cases {
		got, ok := bearerToken(tc.header)
		if got != tc.want || ok != tc.ok {
			t.Errorf("bearerToken(%q) = (%q,%v), want (%q,%v)", tc.header, got, ok, tc.want, tc.ok)
		}
	}
}

func TestSessionHasRole(t *testing.T) {
	var nilSess *Session
	if nilSess.HasRole("admin") {
		t.Errorf("nil session should not have roles")
	}
	s := &Session{Roles: []string{"merchant_owner", "customer"}}
	if !s.HasRole("customer") || !s.HasRole("admin", "merchant_owner") {
		t.Errorf("HasRole should match any")
	}
	if s.HasRole("platform_admin") || s.HasRole() {
		t.Errorf("HasRole should not match unlisted or empty roles")
	}
}
