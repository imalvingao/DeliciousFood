package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
)

// errorEnvelope 用于断言 §5.2 统一错误体。
type errorEnvelope struct {
	Error struct {
		Code      string         `json:"code"`
		Message   string         `json:"message"`
		Details   map[string]any `json:"details"`
		RequestID string         `json:"request_id"`
	} `json:"error"`
}

// decodeError 解析响应为统一错误体并校验基本契约（request_id 非空且与响应头一致、message 非空）。
func decodeError(t *testing.T, w *httptest.ResponseRecorder) errorEnvelope {
	t.Helper()
	var env errorEnvelope
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("响应不是合法 JSON: %v; body=%s", err, w.Body.String())
	}
	if env.Error.Code == "" {
		t.Fatalf("缺少 error.code: %s", w.Body.String())
	}
	if env.Error.Message == "" {
		t.Errorf("缺少 error.message: %s", w.Body.String())
	}
	rid := w.Header().Get(HeaderRequestID)
	if rid == "" {
		t.Errorf("响应缺少 %s 头", HeaderRequestID)
	}
	if env.Error.RequestID != rid {
		t.Errorf("error.request_id = %q, 响应头 %s = %q，应一致", env.Error.RequestID, HeaderRequestID, rid)
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Errorf("Content-Type = %q", ct)
	}
	// 顶层只能有 error 一个键
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &raw); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if len(raw) != 1 || raw["error"] == nil {
		t.Errorf("错误体顶层键应为且仅为 error: %s", w.Body.String())
	}
	return env
}

// serve 以给定路由发起请求。
func serve(r http.Handler, method, target, body string, headers map[string]string) *httptest.ResponseRecorder {
	var req *http.Request
	if body != "" {
		req = httptest.NewRequest(method, target, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	} else {
		req = httptest.NewRequest(method, target, nil)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// newTestRouter 使用默认占位处理器构造路由（固定日志输出到 buffer）。
func newTestRouter(t *testing.T, mut func(*Deps)) (*gin.Engine, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	deps := Deps{Logger: slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))}
	if mut != nil {
		mut(&deps)
	}
	return NewRouter(deps), &buf
}

// stubSessionResolver 返回固定会话的令牌解析器（用于认证/幂等测试）。
func stubSessionResolver(sessions map[string]*Session) TokenResolver {
	return TokenResolverFunc(func(_ context.Context, token string) (*Session, error) {
		if s, ok := sessions[token]; ok {
			return s, nil
		}
		return nil, apperr.Unauthenticated("令牌无效或已过期")
	})
}

// containsAll 判断 s 是否包含全部子串。
func containsAll(s string, subs ...string) bool {
	for _, sub := range subs {
		if !strings.Contains(s, sub) {
			return false
		}
	}
	return true
}
