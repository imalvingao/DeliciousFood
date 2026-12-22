package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
)

func newBodyContext(method, target, body string) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	req := httptest.NewRequest(method, target, nil)
	if body != "" {
		req = httptest.NewRequest(method, target, strings.NewReader(body))
	}
	c.Request = req
	return c, w
}

func TestBindJSON(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		type payload struct {
			Name string `json:"name"`
			Qty  int    `json:"qty"`
		}
		c, _ := newBodyContext(http.MethodPost, "/x", `{"name":"a","qty":2}`)
		var dst payload
		if err := BindJSON(c, &dst); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if dst.Name != "a" || dst.Qty != 2 {
			t.Errorf("dst = %+v", dst)
		}
	})
	t.Run("invalid json", func(t *testing.T) {
		c, _ := newBodyContext(http.MethodPost, "/x", `{"name":`)
		var dst map[string]any
		err := BindJSON(c, &dst)
		if err == nil {
			t.Fatal("expected error")
		}
		if err.Code != apperr.CodeValidationFailed || err.HTTPStatus != http.StatusBadRequest {
			t.Errorf("err = %+v", err)
		}
		if strings.Contains(err.Message, "unexpected") || strings.Contains(err.Message, "EOF") {
			t.Errorf("message leaks parser detail: %s", err.Message)
		}
	})
	t.Run("nil body", func(t *testing.T) {
		gin.SetMode(gin.TestMode)
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/x", nil)
		c.Request.Body = nil
		var dst map[string]any
		if err := BindJSON(c, &dst); err == nil || err.Code != apperr.CodeValidationFailed {
			t.Errorf("err = %+v, want VALIDATION_FAILED", err)
		}
	})
}

func TestValidationFailedFields(t *testing.T) {
	e := ValidationFailed("", FieldError{Field: "name", Message: "必填"})
	if e.Code != apperr.CodeValidationFailed || e.HTTPStatus != http.StatusBadRequest {
		t.Errorf("code/status = %s/%d", e.Code, e.HTTPStatus)
	}
	if e.Message != "请求参数校验失败" {
		t.Errorf("default message = %q", e.Message)
	}
	fields, ok := e.Details["fields"].([]FieldError)
	if !ok || len(fields) != 1 || fields[0].Field != "name" {
		t.Errorf("details = %+v", e.Details)
	}
	// 无字段时 details 为空，Body 不应输出 details 键。
	plain := ValidationFailed("自定义消息")
	if plain.Details != nil {
		t.Errorf("details = %+v, want nil", plain.Details)
	}
	body := apperr.Body(plain, "req-1")
	errObj := body["error"].(map[string]any)
	if _, has := errObj["details"]; has {
		t.Errorf("body should omit details: %v", errObj)
	}
	if errObj["message"] != "自定义消息" {
		t.Errorf("message = %v", errObj["message"])
	}
}

func TestParseTimeRange(t *testing.T) {
	gin.SetMode(gin.TestMode)
	newCtx := func(query string) *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodGet, "/x?"+query, nil)
		return c
	}
	from, to, err := ParseTimeRange(newCtx(""))
	if err != nil || from != nil || to != nil {
		t.Fatalf("empty range = %v %v %v", from, to, err)
	}
	from, to, err = ParseTimeRange(newCtx("from=2026-01-01T00:00:00%2B08:00&to=2026-01-02T00:00:00Z"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if from == nil || to == nil || from.Location() != time.UTC || to.Location() != time.UTC {
		t.Fatalf("from/to should be UTC: %v %v", from, to)
	}
	if !from.Equal(time.Date(2025, 12, 31, 16, 0, 0, 0, time.UTC)) {
		t.Errorf("from = %v, want UTC-converted", from)
	}
	_, _, err = ParseTimeRange(newCtx("from=bad"))
	if err == nil || err.Code != apperr.CodeValidationFailed {
		t.Fatalf("err = %+v, want VALIDATION_FAILED", err)
	}
	if fields, _ := err.Details["fields"].([]FieldError); len(fields) != 1 || fields[0].Field != "from" {
		t.Errorf("fields = %+v", err.Details["fields"])
	}
	_, _, err = ParseTimeRange(newCtx("from=2026-01-03T00:00:00Z&to=2026-01-02T00:00:00Z"))
	if err == nil || err.Code != apperr.CodeValidationFailed {
		t.Fatalf("from>to err = %+v", err)
	}
	if fields, _ := err.Details["fields"].([]FieldError); len(fields) != 1 || fields[0].Field != "from" {
		t.Errorf("from>to fields = %+v", err.Details["fields"])
	}
}
