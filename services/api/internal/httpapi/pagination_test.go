package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
)

func intPtr(v int) *int { return &v }

func TestNormalizePageDefaults(t *testing.T) {
	p, err := NormalizePage(0, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p.Page != DefaultPage || p.PageSize != DefaultPageSize {
		t.Errorf("page = %+v, want {%d %d}", p, DefaultPage, DefaultPageSize)
	}
	if p.Offset() != 0 || p.Limit() != 20 {
		t.Errorf("offset=%d limit=%d, want 0/20", p.Offset(), p.Limit())
	}
}

func TestNormalizePageExplicit(t *testing.T) {
	p, err := NormalizePage(3, 100)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p.Page != 3 || p.PageSize != 100 {
		t.Errorf("page = %+v, want {3 100}", p)
	}
	if p.Offset() != 200 || p.Limit() != 100 {
		t.Errorf("offset=%d limit=%d, want 200/100", p.Offset(), p.Limit())
	}
}

func TestNormalizePageErrors(t *testing.T) {
	cases := []struct {
		name      string
		page      int
		pageSize  int
		wantField string
	}{
		{"page negative", -1, 20, "page"},
		{"page_size zero is default", 1, 0, ""},
		{"page_size negative", 1, -5, "page_size"},
		{"page_size too large", 1, 101, "page_size"},
		{"both invalid", 0, 101, "page_size"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NormalizePage(tc.page, tc.pageSize)
			if tc.wantField == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("expected validation error")
			}
			if err.Code != apperr.CodeValidationFailed || err.HTTPStatus != http.StatusBadRequest {
				t.Errorf("code=%s status=%d, want VALIDATION_FAILED/400", err.Code, err.HTTPStatus)
			}
			fields, _ := err.Details["fields"].([]FieldError)
			if len(fields) != 1 || fields[0].Field != tc.wantField || fields[0].Message == "" {
				t.Errorf("details.fields = %+v, want field %s", fields, tc.wantField)
			}
		})
	}
}

func TestNewPage(t *testing.T) {
	p, err := NewPage(nil, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p.Page != 1 || p.PageSize != 20 {
		t.Errorf("page = %+v, want defaults", p)
	}
	p, err = NewPage(intPtr(2), intPtr(50))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p.Page != 2 || p.PageSize != 50 {
		t.Errorf("page = %+v, want {2 50}", p)
	}
	if _, err := NewPage(intPtr(0), intPtr(101)); err == nil {
		t.Error("expected error for page_size > 100")
	}
}

func TestParsePage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	newCtx := func(query string) *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodGet, "/x?"+query, nil)
		return c
	}
	p, err := ParsePage(newCtx(""))
	if err != nil || p.Page != 1 || p.PageSize != 20 {
		t.Fatalf("default parse = %+v, err=%v", p, err)
	}
	p, err = ParsePage(newCtx("page=4&page_size=10"))
	if err != nil || p.Page != 4 || p.PageSize != 10 {
		t.Fatalf("explicit parse = %+v, err=%v", p, err)
	}
	if _, err := ParsePage(newCtx("page=abc")); err == nil {
		t.Error("expected error for non-integer page")
	} else if fields, _ := err.Details["fields"].([]FieldError); len(fields) != 1 || fields[0].Field != "page" {
		t.Errorf("fields = %+v, want page", fields)
	}
	if _, err := ParsePage(newCtx("page=1&page_size=999")); err == nil {
		t.Error("expected error for page_size > 100")
	}
	if _, err := ParsePage(newCtx("page=-1")); err == nil {
		t.Error("expected error for negative page")
	}
}

func TestNewPageResponse(t *testing.T) {
	page := Page{Page: 2, PageSize: 10}
	resp := NewPageResponse[string](nil, page, 0)
	if resp.Items == nil || len(resp.Items) != 0 {
		t.Errorf("nil items should become empty slice: %#v", resp.Items)
	}
	raw, _ := json.Marshal(resp)
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if items, ok := decoded["items"].([]any); !ok || len(items) != 0 {
		t.Errorf("items json = %#v, want []", decoded["items"])
	}
	if decoded["page"] != float64(2) || decoded["page_size"] != float64(10) || decoded["total"] != float64(0) {
		t.Errorf("pagination fields = %v", decoded)
	}
	resp = NewPageResponse([]string{"a", "b"}, page, -3)
	if resp.Total != 0 || len(resp.Items) != 2 {
		t.Errorf("response = %+v, want total clamped to 0 and items kept", resp)
	}
}
