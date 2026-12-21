package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
)

// idemTestServer 覆写公开的登录接口与受保护的复制场次接口，用于验证幂等中间件行为。
type idemTestServer struct {
	Unimplemented
	mu    sync.Mutex
	calls map[string]int
	fail  map[string]bool
}

func newIdemTestServer() *idemTestServer {
	return &idemTestServer{calls: map[string]int{}, fail: map[string]bool{}}
}

func (s *idemTestServer) count(op string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls[op]
}

func (s *idemTestServer) PostAuthLogin(c *gin.Context) {
	s.handle("login", c)
}

func (s *idemTestServer) PostMerchantSessionsCopy(c *gin.Context) {
	s.handle("copy", c)
}

func (s *idemTestServer) handle(op string, c *gin.Context) {
	var body map[string]any
	_ = json.NewDecoder(c.Request.Body).Decode(&body)
	s.mu.Lock()
	s.calls[op]++
	n := s.calls[op]
	shouldFail := s.fail[op]
	s.mu.Unlock()
	if shouldFail {
		writeAppError(c, errors.New("upstream down: internal detail"))
		return
	}
	if body["invalid"] == true {
		respondError(c, ValidationFailed("请求参数校验失败", FieldError{Field: "x", Message: "无效"}))
		return
	}
	c.JSON(http.StatusCreated, gin.H{"op": op, "call": n, "token_idem": IdempotencyKeyFrom(c), "echo": body["echo"]})
}

func idemDeps(srv *idemTestServer, store *MemoryIdempotencyStore) func(*Deps) {
	return func(d *Deps) {
		d.Server = srv
		if store != nil {
			d.Idempotency = IdempotencyOptions{Store: store}
		}
		d.Auth = stubSessionResolver(map[string]*Session{
			"tok-a": {UserID: "user-a", Roles: []string{"merchant_owner"}},
			"tok-b": {UserID: "user-b", Roles: []string{"merchant_owner"}},
		})
	}
}

func TestIdempotencyReplaysSameKeySameBody(t *testing.T) {
	srv := newIdemTestServer()
	store := NewMemoryIdempotencyStore()
	r, _ := newTestRouter(t, idemDeps(srv, store))
	headers := map[string]string{"Authorization": "Bearer tok-a", "Idempotency-Key": "key-1"}

	w1 := serve(r, http.MethodPost, "/v1/merchant/sessions/copy", `{"echo":"hello"}`, mergeHeaders(headers, map[string]string{HeaderRequestID: "req-first"}))
	if w1.Code != http.StatusCreated {
		t.Fatalf("first status = %d, want 201; body=%s", w1.Code, w1.Body.String())
	}
	if w1.Header().Get(ResponseIdempotencyReplayed) != "" {
		t.Errorf("first response should not be marked replayed")
	}

	w2 := serve(r, http.MethodPost, "/v1/merchant/sessions/copy", `{"echo":"hello"}`, mergeHeaders(headers, map[string]string{HeaderRequestID: "req-second"}))
	if w2.Code != http.StatusCreated {
		t.Fatalf("replay status = %d, want 201", w2.Code)
	}
	if w2.Header().Get(ResponseIdempotencyReplayed) != "true" {
		t.Errorf("replay should set %s=true", ResponseIdempotencyReplayed)
	}
	if w2.Body.String() != w1.Body.String() {
		t.Errorf("replay body = %s, want %s", w2.Body.String(), w1.Body.String())
	}
	if got := w2.Header().Get(HeaderRequestID); got != "req-second" {
		t.Errorf("replay X-Request-Id = %q, want current request id req-second", got)
	}
	if got := srv.count("copy"); got != 1 {
		t.Errorf("handler calls = %d, want 1 (second should be replayed)", got)
	}
	if ct := w2.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Errorf("replay Content-Type = %q", ct)
	}
}

func TestIdempotencyJSONKeyOrderAndWhitespaceEquivalent(t *testing.T) {
	srv := newIdemTestServer()
	r, _ := newTestRouter(t, idemDeps(srv, nil))
	headers := map[string]string{"Authorization": "Bearer tok-a", "Idempotency-Key": "key-canon"}

	w1 := serve(r, http.MethodPost, "/v1/merchant/sessions/copy", `{"a":1,"b":"x"}`, headers)
	if w1.Code != http.StatusCreated {
		t.Fatalf("first status = %d", w1.Code)
	}
	w2 := serve(r, http.MethodPost, "/v1/merchant/sessions/copy", "{\n  \"b\": \"x\",\n  \"a\": 1\n}", headers)
	if w2.Code != http.StatusCreated || w2.Header().Get(ResponseIdempotencyReplayed) != "true" {
		t.Fatalf("semantically equal body should replay: status=%d replayed=%q body=%s", w2.Code, w2.Header().Get(ResponseIdempotencyReplayed), w2.Body.String())
	}
	if srv.count("copy") != 1 {
		t.Errorf("handler calls = %d, want 1", srv.count("copy"))
	}
}

func TestIdempotencySameKeyDifferentBodyConflict(t *testing.T) {
	srv := newIdemTestServer()
	r, _ := newTestRouter(t, idemDeps(srv, nil))
	headers := map[string]string{"Authorization": "Bearer tok-a", "Idempotency-Key": "key-2"}

	w1 := serve(r, http.MethodPost, "/v1/merchant/sessions/copy", `{"echo":"one"}`, headers)
	if w1.Code != http.StatusCreated {
		t.Fatalf("first status = %d", w1.Code)
	}
	w2 := serve(r, http.MethodPost, "/v1/merchant/sessions/copy", `{"echo":"two"}`, headers)
	if w2.Code != http.StatusConflict {
		t.Fatalf("conflict status = %d, want 409; body=%s", w2.Code, w2.Body.String())
	}
	env := decodeError(t, w2)
	if env.Error.Code != apperr.CodeIdempotencyConflict {
		t.Errorf("code = %s, want IDEMPOTENCY_CONFLICT", env.Error.Code)
	}
	if srv.count("copy") != 1 {
		t.Errorf("handler calls = %d, want 1", srv.count("copy"))
	}
}

func TestIdempotencyDifferentKeyExecutesAgain(t *testing.T) {
	srv := newIdemTestServer()
	r, _ := newTestRouter(t, idemDeps(srv, nil))
	w1 := serve(r, http.MethodPost, "/v1/merchant/sessions/copy", `{"echo":"same"}`, map[string]string{"Authorization": "Bearer tok-a", "Idempotency-Key": "k-a"})
	w2 := serve(r, http.MethodPost, "/v1/merchant/sessions/copy", `{"echo":"same"}`, map[string]string{"Authorization": "Bearer tok-a", "Idempotency-Key": "k-b"})
	if w1.Code != http.StatusCreated || w2.Code != http.StatusCreated {
		t.Fatalf("statuses = %d,%d want 201,201", w1.Code, w2.Code)
	}
	if w2.Header().Get(ResponseIdempotencyReplayed) != "" {
		t.Errorf("different key must not replay")
	}
	if srv.count("copy") != 2 {
		t.Errorf("handler calls = %d, want 2", srv.count("copy"))
	}
}

func TestIdempotencyScopeSeparatesRoutesAndUsers(t *testing.T) {
	srv := newIdemTestServer()
	r, _ := newTestRouter(t, idemDeps(srv, nil))

	// 同 key 不同路由（公开登录接口 vs 商户复制接口）互不影响
	wLogin := serve(r, http.MethodPost, "/v1/auth/login", `{"echo":"x"}`, map[string]string{"Idempotency-Key": "shared-key"})
	if wLogin.Code != http.StatusCreated {
		t.Fatalf("login status = %d", wLogin.Code)
	}
	wCopyA := serve(r, http.MethodPost, "/v1/merchant/sessions/copy", `{"echo":"x"}`, map[string]string{"Authorization": "Bearer tok-a", "Idempotency-Key": "shared-key"})
	if wCopyA.Code != http.StatusCreated || wCopyA.Header().Get(ResponseIdempotencyReplayed) != "" {
		t.Fatalf("copy(user a) status = %d replayed=%q; route scope should be independent", wCopyA.Code, wCopyA.Header().Get(ResponseIdempotencyReplayed))
	}

	// 同 key 同路由不同用户互不影响
	wCopyB := serve(r, http.MethodPost, "/v1/merchant/sessions/copy", `{"echo":"x"}`, map[string]string{"Authorization": "Bearer tok-b", "Idempotency-Key": "shared-key"})
	if wCopyB.Code != http.StatusCreated || wCopyB.Header().Get(ResponseIdempotencyReplayed) != "" {
		t.Fatalf("copy(user b) status = %d replayed=%q; user scope should be independent", wCopyB.Code, wCopyB.Header().Get(ResponseIdempotencyReplayed))
	}
	if srv.count("login") != 1 || srv.count("copy") != 2 {
		t.Errorf("calls login=%d copy=%d, want 1 and 2", srv.count("login"), srv.count("copy"))
	}
}

func TestIdempotencyBodyKey(t *testing.T) {
	srv := newIdemTestServer()
	r, _ := newTestRouter(t, idemDeps(srv, nil))

	w1 := serve(r, http.MethodPost, "/v1/auth/login", `{"idempotency_key":"body-key-1","echo":"v"}`, nil)
	if w1.Code != http.StatusCreated {
		t.Fatalf("first status = %d; body=%s", w1.Code, w1.Body.String())
	}
	if env := mustJSON(t, w1.Body.Bytes()); env["token_idem"] != "body-key-1" {
		t.Errorf("handler should see parsed body idempotency_key; got %v", env["token_idem"])
	}
	w2 := serve(r, http.MethodPost, "/v1/auth/login", `{"echo":"v","idempotency_key":"body-key-1"}`, nil)
	if w2.Code != http.StatusCreated || w2.Header().Get(ResponseIdempotencyReplayed) != "true" {
		t.Fatalf("body-key replay failed: status=%d replayed=%q body=%s", w2.Code, w2.Header().Get(ResponseIdempotencyReplayed), w2.Body.String())
	}
	if srv.count("login") != 1 {
		t.Errorf("handler calls = %d, want 1", srv.count("login"))
	}
	// 同 body key 不同业务字段 → 冲突
	w3 := serve(r, http.MethodPost, "/v1/auth/login", `{"echo":"different","idempotency_key":"body-key-1"}`, nil)
	if w3.Code != http.StatusConflict {
		t.Fatalf("body-key conflict status = %d, want 409", w3.Code)
	}
	if env := decodeError(t, w3); env.Error.Code != apperr.CodeIdempotencyConflict {
		t.Errorf("code = %s", env.Error.Code)
	}
}

func TestIdempotencyHeaderTakesPrecedenceOverBody(t *testing.T) {
	srv := newIdemTestServer()
	r, _ := newTestRouter(t, idemDeps(srv, nil))
	w := serve(r, http.MethodPost, "/v1/merchant/sessions/copy", `{"idempotency_key":"body-k","echo":"x"}`, map[string]string{"Authorization": "Bearer tok-a", "Idempotency-Key": "header-k"})
	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d", w.Code)
	}
	if got := w.Header().Get(ResponseIdempotencyReplayed); got != "" {
		t.Errorf("first call should not replay")
	}
	if idem := mustJSON(t, w.Body.Bytes())["token_idem"]; idem != "header-k" {
		t.Errorf("header key should take precedence over body key; handler saw %v", idem)
	}
	// 相同 header key + 相同 body → 重放
	w2 := serve(r, http.MethodPost, "/v1/merchant/sessions/copy", `{"idempotency_key":"body-k","echo":"x"}`, map[string]string{"Authorization": "Bearer tok-a", "Idempotency-Key": "header-k"})
	if w2.Code != http.StatusCreated || w2.Header().Get(ResponseIdempotencyReplayed) != "true" {
		t.Errorf("header-key replay status=%d replayed=%q body=%s", w2.Code, w2.Header().Get(ResponseIdempotencyReplayed), w2.Body.String())
	}
	// 相同 header key 但 body 不同 → 冲突
	w3 := serve(r, http.MethodPost, "/v1/merchant/sessions/copy", `{"idempotency_key":"other-body","echo":"x"}`, map[string]string{"Authorization": "Bearer tok-a", "Idempotency-Key": "header-k"})
	if w3.Code != http.StatusConflict {
		t.Errorf("different body under same header key status=%d, want 409", w3.Code)
	}
}

func TestIdempotencyKeyTooLongValidation(t *testing.T) {
	srv := newIdemTestServer()
	r, _ := newTestRouter(t, idemDeps(srv, nil))
	long := make([]byte, 129)
	for i := range long {
		long[i] = 'k'
	}
	w := serve(r, http.MethodPost, "/v1/merchant/sessions/copy", `{}`, map[string]string{"Authorization": "Bearer tok-a", "Idempotency-Key": string(long)})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", w.Code)
	}
	env := decodeError(t, w)
	if env.Error.Code != apperr.CodeValidationFailed {
		t.Errorf("code = %s", env.Error.Code)
	}
	fields, _ := env.Error.Details["fields"].([]any)
	if len(fields) != 1 {
		t.Errorf("details.fields = %v, want 1 item", env.Error.Details["fields"])
	}
	if srv.count("copy") != 0 {
		t.Errorf("handler should not be called on invalid key")
	}
}

func TestIdempotencyDoesNotCacheServerError(t *testing.T) {
	srv := newIdemTestServer()
	srv.fail["copy"] = true
	r, _ := newTestRouter(t, idemDeps(srv, nil))
	headers := map[string]string{"Authorization": "Bearer tok-a", "Idempotency-Key": "key-500"}

	w1 := serve(r, http.MethodPost, "/v1/merchant/sessions/copy", `{"echo":"x"}`, headers)
	if w1.Code != http.StatusInternalServerError {
		t.Fatalf("first status = %d, want 500", w1.Code)
	}
	env := decodeError(t, w1)
	if env.Error.Code != apperr.CodeInternalError {
		t.Errorf("code = %s", env.Error.Code)
	}
	if containsAll(w1.Body.String(), "internal detail") {
		t.Errorf("500 body leaked internal error: %s", w1.Body.String())
	}

	srv.mu.Lock()
	srv.fail["copy"] = false
	srv.mu.Unlock()
	w2 := serve(r, http.MethodPost, "/v1/merchant/sessions/copy", `{"echo":"x"}`, headers)
	if w2.Code != http.StatusCreated {
		t.Fatalf("retry after 500 status = %d, want 201 (5xx must not be cached)", w2.Code)
	}
	if w2.Header().Get(ResponseIdempotencyReplayed) != "" {
		t.Errorf("retry after 500 must not be a replay")
	}
	if srv.count("copy") != 2 {
		t.Errorf("handler calls = %d, want 2", srv.count("copy"))
	}
}

func TestIdempotencyDoesNotCacheClientError(t *testing.T) {
	srv := newIdemTestServer()
	r, _ := newTestRouter(t, idemDeps(srv, nil))
	headers := map[string]string{"Authorization": "Bearer tok-a", "Idempotency-Key": "key-400"}
	w1 := serve(r, http.MethodPost, "/v1/merchant/sessions/copy", `{"invalid":true}`, headers)
	if w1.Code != http.StatusBadRequest {
		t.Fatalf("first status = %d, want 400", w1.Code)
	}
	if env := decodeError(t, w1); env.Error.Code != apperr.CodeValidationFailed {
		t.Errorf("code = %s", env.Error.Code)
	}
	w2 := serve(r, http.MethodPost, "/v1/merchant/sessions/copy", `{"invalid":true}`, headers)
	if w2.Code != http.StatusBadRequest || w2.Header().Get(ResponseIdempotencyReplayed) != "" {
		t.Errorf("4xx must not be cached: status=%d replayed=%q", w2.Code, w2.Header().Get(ResponseIdempotencyReplayed))
	}
	if srv.count("copy") != 2 {
		t.Errorf("handler calls = %d, want 2", srv.count("copy"))
	}
}

func TestIdempotencyIgnoredForReadRequests(t *testing.T) {
	srv := newIdemTestServer()
	r, _ := newTestRouter(t, idemDeps(srv, nil))
	// GET 请求即使带 Idempotency-Key 也不参与幂等（且未认证返回 401，未进入 handler）
	w := serve(r, http.MethodGet, "/v1/merchant/sessions", "", map[string]string{"Authorization": "Bearer tok-a", "Idempotency-Key": "key-get"})
	if w.Code != http.StatusNotImplemented {
		t.Fatalf("status = %d, want 501 (placeholder)", w.Code)
	}
	if w.Header().Get(ResponseIdempotencyReplayed) != "" {
		t.Errorf("GET should not be replayed")
	}
}

func TestIdempotencyWithoutKeyPassesThrough(t *testing.T) {
	srv := newIdemTestServer()
	r, _ := newTestRouter(t, idemDeps(srv, nil))
	for i := 0; i < 2; i++ {
		w := serve(r, http.MethodPost, "/v1/merchant/sessions/copy", `{"echo":"x"}`, map[string]string{"Authorization": "Bearer tok-a"})
		if w.Code != http.StatusCreated {
			t.Fatalf("status = %d", w.Code)
		}
	}
	if srv.count("copy") != 2 {
		t.Errorf("handler calls = %d, want 2 without idempotency key", srv.count("copy"))
	}
}

func TestMemoryIdempotencyStoreTTLAndPurge(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s := NewMemoryIdempotencyStore()
	s.now = func() time.Time { return now }
	rec := &IdempotencyRecord{RequestHash: "h", Status: 201, Body: []byte(`{"ok":true}`), Header: http.Header{}}
	s.Put("scope", "k1", rec, 10*time.Minute)
	s.Put("scope", "k2", rec, time.Minute)

	if got, ok := s.Get("scope", "k1"); !ok || got != rec {
		t.Fatalf("k1 should exist")
	}
	now = now.Add(2 * time.Minute)
	if _, ok := s.Get("scope", "k2"); ok {
		t.Errorf("k2 should be expired")
	}
	if got, ok := s.Get("scope", "k1"); !ok || got != rec {
		t.Errorf("k1 should still exist")
	}
	s.Put("scope", "k3", rec, time.Minute)
	now = now.Add(2 * time.Minute)
	s.Put("scope", "k4", rec, time.Hour)
	if n := s.PurgeExpired(); n != 1 {
		t.Errorf("PurgeExpired = %d, want 1", n)
	}
	if _, ok := s.Get("scope", "k4"); !ok {
		t.Errorf("k4 should remain after purge")
	}
	now = now.Add(time.Hour)
	if _, ok := s.Get("scope", "k3"); ok {
		t.Errorf("k3 should be purged")
	}
	// 无 TTL（零值）永不过期
	s.Put("scope", "forever", rec, 0)
	now = now.Add(100 * 365 * 24 * time.Hour)
	if _, ok := s.Get("scope", "forever"); !ok {
		t.Errorf("zero ttl record should not expire")
	}
}

func mergeHeaders(base, extra map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range base {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}

func mustJSON(t *testing.T, b []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("invalid json: %v; body=%s", err, string(b))
	}
	return m
}
