package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
)

func TestRequestIDFromEmpty(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	if got := RequestIDFrom(c); got != "" {
		t.Errorf("RequestIDFrom = %q, want empty", got)
	}
	c.Set(ctxRequestID, 123)
	if got := RequestIDFrom(c); got != "" {
		t.Errorf("RequestIDFrom non-string = %q, want empty", got)
	}
}

func TestRequestIDTrimsAndGenerates(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(RequestID())
	r.GET("/x", func(c *gin.Context) { c.String(http.StatusOK, RequestIDFrom(c)) })

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set(HeaderRequestID, "  req-trimmed  ")
	r.ServeHTTP(w, req)
	if got := w.Header().Get(HeaderRequestID); got != "req-trimmed" {
		t.Errorf("header = %q, want trimmed value", got)
	}
	if w.Body.String() != "req-trimmed" {
		t.Errorf("context value = %q", w.Body.String())
	}

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/x", nil))
	got := w.Header().Get(HeaderRequestID)
	if len(got) != 26 {
		t.Errorf("generated request id = %q (len %d), want 26-char ULID", got, len(got))
	}
	if w.Body.String() != got {
		t.Errorf("context value %q != header %q", w.Body.String(), got)
	}

	// 恰好 64 字符允许透传，65 字符重新生成
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set(HeaderRequestID, strings.Repeat("a", 64))
	r.ServeHTTP(w, req)
	if got := w.Header().Get(HeaderRequestID); got != strings.Repeat("a", 64) {
		t.Errorf("64-char id not passed through: len=%d", len(got))
	}
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set(HeaderRequestID, strings.Repeat("a", 65))
	r.ServeHTTP(w, req)
	if got := w.Header().Get(HeaderRequestID); got == strings.Repeat("a", 65) {
		t.Errorf("65-char id should be regenerated")
	}
}

func TestHashUserID(t *testing.T) {
	if got := HashUserID(""); got != "" {
		t.Errorf("HashUserID(empty) = %q, want empty", got)
	}
	a := HashUserID("user-123")
	b := HashUserID("user-123")
	c := HashUserID("user-124")
	if len(a) != 12 {
		t.Errorf("hash len = %d, want 12", len(a))
	}
	if a != b {
		t.Errorf("hash not deterministic: %q vs %q", a, b)
	}
	if a == c {
		t.Errorf("different users hash equal: %q", a)
	}
	if strings.Contains(a, "user-123") {
		t.Errorf("hash leaks raw user id")
	}
}

func TestAccessLogJSONAttributes(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(RequestID(), AccessLog(logger), Auth(stubSessionResolver(map[string]*Session{
		"tok-1": {UserID: "user-secret-001", Roles: []string{"customer"}},
	})))
	r.GET("/v1/auth/me", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"ok": true}) })
	r.GET("/healthz", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/auth/me", nil)
	req.Header.Set(HeaderRequestID, "req-log-1")
	req.Header.Set("Authorization", "Bearer tok-1")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	var entry map[string]any
	if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
		t.Fatalf("log is not JSON: %v; %s", err, buf.String())
	}
	if entry["msg"] != "http_request" {
		t.Errorf("msg = %v", entry["msg"])
	}
	if entry["request_id"] != "req-log-1" || entry["route"] != "/v1/auth/me" || entry["method"] != "GET" {
		t.Errorf("log fields = %v", entry)
	}
	if entry["status"] != float64(http.StatusOK) {
		t.Errorf("status = %v", entry["status"])
	}
	if _, ok := entry["latency_ms"]; !ok {
		t.Errorf("missing latency_ms: %v", entry)
	}
	if entry["user_id"] != HashUserID("user-secret-001") {
		t.Errorf("user_id = %v, want hashed %s", entry["user_id"], HashUserID("user-secret-001"))
	}
	if strings.Contains(buf.String(), "user-secret-001") || strings.Contains(buf.String(), "tok-1") {
		t.Errorf("log leaks raw user id or token: %s", buf.String())
	}

	// 未认证/公开请求不应出现 user_id
	buf.Reset()
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/healthz", nil))
	entry = map[string]any{}
	if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
		t.Fatalf("log is not JSON: %v", err)
	}
	if _, has := entry["user_id"]; has {
		t.Errorf("unauthenticated request should not log user_id: %v", entry)
	}
	if entry["status"] != float64(http.StatusNoContent) {
		t.Errorf("status = %v, want 204", entry["status"])
	}
}

func TestAccessLogUnmatchedRoute(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(RequestID(), AccessLog(logger))
	r.NoRoute(noRouteHandler)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/nope", nil))
	var entry map[string]any
	if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
		t.Fatalf("log is not JSON: %v; %s", err, buf.String())
	}
	if entry["route"] != "unmatched" {
		t.Errorf("route = %v, want unmatched", entry["route"])
	}
	if entry["status"] != float64(http.StatusNotFound) {
		t.Errorf("status = %v, want 404", entry["status"])
	}
	if _, has := entry["request_id"]; !has {
		t.Errorf("missing request_id: %v", entry)
	}
}

func TestRecoveryLogsStackAndDoesNotLeak(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(RequestID(), Recovery(logger))
	r.GET("/panic", func(c *gin.Context) { panic("secret internal detail") })

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/panic", nil)
	req.Header.Set(HeaderRequestID, "req-panic")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", w.Code)
	}
	env := decodeError(t, w)
	if env.Error.Code != "INTERNAL_ERROR" {
		t.Errorf("code = %s", env.Error.Code)
	}
	if strings.Contains(w.Body.String(), "secret internal detail") {
		t.Errorf("response leaks panic value: %s", w.Body.String())
	}
	if !containsAll(buf.String(), `"msg":"panic_recovered"`, `"request_id":"req-panic"`, `"stack":"`, "goroutine") {
		t.Errorf("panic log missing fields: %s", buf.String())
	}
}

// setTestRequestID 模拟 RequestID 中间件写入 context 与响应头。
func setTestRequestID(c *gin.Context, rid string) {
	c.Set(ctxRequestID, rid)
	c.Header(HeaderRequestID, rid)
}

func TestRespondErrorNilAndZeroStatus(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Run("nil error becomes internal", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/x", nil)
		setTestRequestID(c, "req-nil")
		respondError(c, nil)
		if w.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d", w.Code)
		}
		env := decodeError(t, w)
		if env.Error.Code != "INTERNAL_ERROR" || env.Error.RequestID != "req-nil" {
			t.Errorf("env = %+v", env.Error)
		}
	})
	t.Run("zero status filled from code", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/x", nil)
		setTestRequestID(c, "req-zero")
		respondError(c, &apperr.E{Code: apperr.CodeNotFound, Message: "不存在"})
		if w.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404", w.Code)
		}
		env := decodeError(t, w)
		if env.Error.Code != "NOT_FOUND" {
			t.Errorf("code = %s", env.Error.Code)
		}
	})
	t.Run("writeError maps code status", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/x", nil)
		setTestRequestID(c, "req-w")
		writeError(c, 0, apperr.CodeRateLimited, "慢一点", map[string]any{"retry_after": 1})
		if w.Code != http.StatusTooManyRequests {
			t.Fatalf("status = %d, want 429", w.Code)
		}
		env := decodeError(t, w)
		if env.Error.Code != "RATE_LIMITED" || env.Error.Details["retry_after"] != float64(1) {
			t.Errorf("env = %+v", env.Error)
		}
	})
}

func TestWriteAppErrorNormalizes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/x", nil)
	setTestRequestID(c, "req-err")
	writeAppError(c, errors.New("driver: duplicate entry 'x' for key 'PRIMARY'"))
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", w.Code)
	}
	env := decodeError(t, w)
	if env.Error.Code != "INTERNAL_ERROR" {
		t.Errorf("code = %s", env.Error.Code)
	}
	if strings.Contains(w.Body.String(), "duplicate entry") || strings.Contains(w.Body.String(), "driver") {
		t.Errorf("response leaks DB error: %s", w.Body.String())
	}
}

func TestNotImplementedAndNoRouteHandlers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/x", nil)
	setTestRequestID(c, "req-ni")
	notImplemented(c)
	if w.Code != http.StatusNotImplemented {
		t.Fatalf("notImplemented status = %d, want 501", w.Code)
	}
	if env := decodeError(t, w); env.Error.Code != "NOT_IMPLEMENTED" {
		t.Errorf("code = %s", env.Error.Code)
	}

	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/x", nil)
	setTestRequestID(c, "req-nr")
	noRouteHandler(c)
	if w.Code != http.StatusNotFound {
		t.Fatalf("noRouteHandler status = %d, want 404", w.Code)
	}
	if env := decodeError(t, w); env.Error.Code != "NOT_FOUND" {
		t.Errorf("code = %s", env.Error.Code)
	}
}

func TestBindErrorHandlerNon400IsInternal(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/x", nil)
	setTestRequestID(c, "req-bind")
	bindErrorHandler(c, errors.New("unexpected panic-like failure"), http.StatusInternalServerError)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", w.Code)
	}
	env := decodeError(t, w)
	if env.Error.Code != "INTERNAL_ERROR" {
		t.Errorf("code = %s", env.Error.Code)
	}
	if strings.Contains(w.Body.String(), "panic-like") {
		t.Errorf("leaks bind error: %s", w.Body.String())
	}
}

func TestBindErrorHandler400BuildsValidationDetails(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/x", nil)
	setTestRequestID(c, "req-bind400")
	bindErrorHandler(c, errors.New("Invalid format for parameter page: strconv.Atoi: parsing \"abc\": invalid syntax"), http.StatusBadRequest)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", w.Code)
	}
	env := decodeError(t, w)
	if env.Error.Code != "VALIDATION_FAILED" {
		t.Errorf("code = %s", env.Error.Code)
	}
	if strings.Contains(w.Body.String(), "strconv") || strings.Contains(w.Body.String(), "invalid syntax") {
		t.Errorf("leaks parser detail: %s", w.Body.String())
	}
	fields, _ := env.Error.Details["fields"].([]any)
	if len(fields) != 1 {
		t.Fatalf("details.fields = %v", env.Error.Details)
	}
	f := fields[0].(map[string]any)
	if f["field"] != "page" || f["message"] != "参数格式不正确" {
		t.Errorf("field = %v", f)
	}
}

func TestParseBindErrorMessage(t *testing.T) {
	cases := []struct {
		raw       string
		wantField string
		wantMsg   string
	}{
		{"Invalid format for parameter page: strconv.Atoi: parsing \"x\": invalid syntax", "page", "参数格式不正确"},
		{"Query argument code is required, but not found", "code", "缺少必填查询参数"},
		{"Header argument Idempotency-Key is required, but not found", "Idempotency-Key", "缺少必填请求头"},
		{"Error unmarshaling parameter 'id' as JSON", "id", "参数格式不正确"},
		{"Expected one value for Idempotency-Key, got 2", "Idempotency-Key", "请求头只能出现一次"},
		{"Parameter scope_type is required", "scope_type", "缺少必填参数"},
		{"something totally different", "", "请求参数格式不正确"},
	}
	for _, tc := range cases {
		t.Run(tc.raw, func(t *testing.T) {
			field, msg := parseBindErrorMessage(tc.raw)
			if field != tc.wantField || msg != tc.wantMsg {
				t.Errorf("got (%q, %q), want (%q, %q)", field, msg, tc.wantField, tc.wantMsg)
			}
		})
	}
}
