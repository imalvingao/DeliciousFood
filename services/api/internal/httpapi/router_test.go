package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/featureflag"
)

func TestHealthzReturnsOK(t *testing.T) {
	r := NewRouter(Deps{})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid json: %v; body=%s", err, w.Body.String())
	}
	if body["status"] != "ok" {
		t.Errorf("body.status = %v, want ok", body["status"])
	}
	if len(body) != 1 {
		t.Errorf("body keys = %v, want only status", body)
	}
	if rid := w.Header().Get(HeaderRequestID); rid == "" {
		t.Errorf("missing %s response header", HeaderRequestID)
	}
}

func TestRequestIDPassthrough(t *testing.T) {
	r := NewRouter(Deps{})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.Header.Set(HeaderRequestID, "req-abc-123")
	r.ServeHTTP(w, req)
	if got := w.Header().Get(HeaderRequestID); got != "req-abc-123" {
		t.Errorf("request id = %q, want passthrough", got)
	}
}

func TestRequestIDTooLongRegenerated(t *testing.T) {
	r := NewRouter(Deps{})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.Header.Set(HeaderRequestID, string(make([]byte, 100)))
	r.ServeHTTP(w, req)
	got := w.Header().Get(HeaderRequestID)
	if got == "" || len(got) != 26 {
		t.Errorf("request id = %q (len %d), want regenerated 26-char ULID", got, len(got))
	}
}

func TestReadyzDegradedWhenNoDB(t *testing.T) {
	r := NewRouter(Deps{DB: nil})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", w.Code)
	}
	var body struct {
		Error struct {
			Code      string `json:"code"`
			Message   string `json:"message"`
			RequestID string `json:"request_id"`
		} `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if body.Error.Code != "DEPENDENCY_UNAVAILABLE" {
		t.Errorf("error.code = %q", body.Error.Code)
	}
	if body.Error.RequestID == "" {
		t.Errorf("error.request_id empty")
	}
}

func TestUnknownRoute404(t *testing.T) {
	r := NewRouter(Deps{})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/no-such", nil))
	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", w.Code)
	}
}

func TestRecoveryReturnsUnifiedError(t *testing.T) {
	r := NewRouter(Deps{})
	r.GET("/boom", func(c *gin.Context) { panic("boom") })
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/boom", nil))
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", w.Code)
	}
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if body.Error.Code != "INTERNAL_ERROR" {
		t.Errorf("error.code = %q, want INTERNAL_ERROR", body.Error.Code)
	}
}

func TestFeatureFlagKnownKeysAreCanonical(t *testing.T) {
	keys := featureflag.KnownKeys()
	want := []string{
		"trade.payment", "trade.booking", "content.publish", "content.creation",
		"co_creation.enabled", "channel.external", "city_agent.enabled",
		"city_official_account.enabled", "billing.saas_fee", "agent_revenue.enabled",
		"ai.material", "ai.business", "ai.city", "pilot.whitelist_only",
		"review.enabled", "moderation.auto_approve", "booking.trial_no_payment",
	}
	if len(keys) != len(want) {
		t.Fatalf("known keys len = %d, want %d", len(keys), len(want))
	}
	for _, k := range want {
		if !featureflag.IsKnown(k) {
			t.Errorf("featureflag.IsKnown(%q) = false", k)
		}
	}
	if featureflag.IsKnown("trade.unknown") {
		t.Errorf("unknown key reported as known")
	}
}
