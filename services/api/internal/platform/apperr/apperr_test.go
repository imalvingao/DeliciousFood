package apperr

import (
	"errors"
	"net/http"
	"testing"
)

func TestFromWrapsUnknownAsInternal(t *testing.T) {
	e := From(errors.New("db down: secret"))
	if e.Code != CodeInternalError || e.HTTPStatus != http.StatusInternalServerError {
		t.Fatalf("got %+v", e)
	}
	if e.Message == "db down: secret" {
		t.Errorf("underlying error leaked to client message")
	}
}

func TestFromKeepsAppError(t *testing.T) {
	src := Validation("手机号格式不正确").WithDetails(map[string]any{"field": "phone"})
	got := From(src)
	if got.Code != CodeValidationFailed || got.HTTPStatus != http.StatusBadRequest {
		t.Fatalf("got %+v", got)
	}
	if got.Details["field"] != "phone" {
		t.Errorf("details lost: %+v", got.Details)
	}
}

func TestBodyShape(t *testing.T) {
	b := Body(NotFound("预约不存在"), "req-1")
	m, ok := b["error"].(map[string]any)
	if !ok {
		t.Fatalf("body = %+v", b)
	}
	if m["code"] != "NOT_FOUND" || m["message"] != "预约不存在" || m["request_id"] != "req-1" {
		t.Errorf("body.error = %+v", m)
	}
	if _, has := m["details"]; has {
		t.Errorf("empty details should be omitted")
	}
}

func TestErrorMessage(t *testing.T) {
	var e *E
	if e.Error() != "<nil>" {
		t.Errorf("nil Error() = %q", e.Error())
	}
	if got := Forbidden("无权访问").Error(); got == "" {
		t.Errorf("empty Error()")
	}
}
