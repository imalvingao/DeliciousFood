package httpapi

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func newIdemHelperContext(method, target, body string, headers map[string]string) *gin.Context {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, target, nil)
	} else {
		req = httptest.NewRequest(method, target, strings.NewReader(body))
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	c.Request = req
	return c
}

func TestExtractIdempotencyKey(t *testing.T) {
	t.Run("header", func(t *testing.T) {
		c := newIdemHelperContext(http.MethodPost, "/x", `{"a":1}`, map[string]string{HeaderIdempotencyKey: "  key-1  "})
		key, body, has := extractIdempotencyKey(c)
		if key != "key-1" || !has || string(body) != `{"a":1}` {
			t.Errorf("got key=%q body=%q has=%v", key, body, has)
		}
		// 请求体应被回填供 handler 再次读取
		rest, _ := io.ReadAll(c.Request.Body)
		if string(rest) != `{"a":1}` {
			t.Errorf("body not restored: %q", rest)
		}
	})
	t.Run("body key", func(t *testing.T) {
		c := newIdemHelperContext(http.MethodPost, "/x", `{"idempotency_key":"body-key","a":1}`, nil)
		key, _, _ := extractIdempotencyKey(c)
		if key != "body-key" {
			t.Errorf("key = %q", key)
		}
		rest, _ := io.ReadAll(c.Request.Body)
		if string(rest) != `{"idempotency_key":"body-key","a":1}` {
			t.Errorf("body not restored: %q", rest)
		}
	})
	t.Run("header precedence over body", func(t *testing.T) {
		c := newIdemHelperContext(http.MethodPost, "/x", `{"idempotency_key":"body-key"}`, map[string]string{HeaderIdempotencyKey: "header-key"})
		key, _, _ := extractIdempotencyKey(c)
		if key != "header-key" {
			t.Errorf("key = %q, want header-key", key)
		}
	})
	t.Run("whitespace header falls back to body", func(t *testing.T) {
		c := newIdemHelperContext(http.MethodPost, "/x", `{"idempotency_key":"body-key"}`, map[string]string{HeaderIdempotencyKey: "   "})
		key, _, _ := extractIdempotencyKey(c)
		if key != "body-key" {
			t.Errorf("key = %q, want body-key", key)
		}
	})
	t.Run("no key", func(t *testing.T) {
		for _, body := range []string{"", "   ", `{"a":1}`, `not-json`, `{"idempotency_key":123}`, `{"idempotency_key":null}`} {
			c := newIdemHelperContext(http.MethodPost, "/x", body, nil)
			key, _, _ := extractIdempotencyKey(c)
			if key != "" {
				t.Errorf("body %q: key = %q, want empty", body, key)
			}
		}
	})
	t.Run("nil body", func(t *testing.T) {
		c := newIdemHelperContext(http.MethodPost, "/x", "", nil)
		c.Request.Body = nil
		if key, _, has := extractIdempotencyKey(c); key != "" || has {
			t.Errorf("key=%q has=%v", key, has)
		}
	})
}

func TestCanonicalRequestHash(t *testing.T) {
	base := canonicalRequestHash(http.MethodPost, "/v1/auth/login", []byte(`{"a":1,"b":{"y":2,"x":3}}`))
	same := canonicalRequestHash(http.MethodPost, "/v1/auth/login", []byte("  {\n \"b\": {\"x\":3, \"y\":2},\n \"a\": 1 }\n"))
	if base != same {
		t.Errorf("equivalent JSON should hash equal:\n%s\n%s", base, same)
	}
	diffs := []struct {
		name          string
		method, route string
		body          string
	}{
		{"different value", http.MethodPost, "/v1/auth/login", `{"a":2,"b":{"y":2,"x":3}}`},
		{"different method", http.MethodPut, "/v1/auth/login", `{"a":1,"b":{"y":2,"x":3}}`},
		{"different route", http.MethodPost, "/v1/auth/logout", `{"a":1,"b":{"y":2,"x":3}}`},
		{"extra field", http.MethodPost, "/v1/auth/login", `{"a":1,"b":{"y":2,"x":3},"c":4}`},
	}
	for _, d := range diffs {
		if got := canonicalRequestHash(d.method, d.route, []byte(d.body)); got == base {
			t.Errorf("%s: hash should differ", d.name)
		}
	}
	empty := canonicalRequestHash(http.MethodPost, "/v1/auth/login", nil)
	blank := canonicalRequestHash(http.MethodPost, "/v1/auth/login", []byte("  \n"))
	if empty != blank {
		t.Errorf("nil and whitespace body should hash equal")
	}
	if empty == base {
		t.Errorf("empty body should differ from non-empty")
	}
	// 非 JSON 请求体按原始字节（去首尾空白）哈希
	raw1 := canonicalRequestHash(http.MethodPost, "/x", []byte("  plain body  "))
	raw2 := canonicalRequestHash(http.MethodPost, "/x", []byte("plain body"))
	if raw1 != raw2 {
		t.Errorf("non-JSON trimmed bodies should hash equal")
	}
	if canonicalRequestHash(http.MethodPost, "/x", []byte("plain body")) == canonicalRequestHash(http.MethodPost, "/x", []byte("other")) {
		t.Errorf("different raw bodies hash equal")
	}
	// 不同 JSON 数字字面量不应归一为同一值以外的东西：1 与 1.0 语义未承诺，但 "1" 与 1 必须不同
	if canonicalRequestHash(http.MethodPost, "/x", []byte(`{"a":"1"}`)) == canonicalRequestHash(http.MethodPost, "/x", []byte(`{"a":1}`)) {
		t.Errorf("string and number should hash differently")
	}
}

func TestCaptureWriter(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	cw := &captureWriter{ResponseWriter: c.Writer}
	n, err := cw.WriteString("hello")
	if err != nil || n != 5 {
		t.Fatalf("WriteString = %d, %v", n, err)
	}
	if cw.status != http.StatusOK {
		t.Errorf("status = %d, want implicit 200", cw.status)
	}
	if cw.buf.String() != "hello" || rec.Body.String() != "hello" {
		t.Errorf("buffered=%q underlying=%q", cw.buf.String(), rec.Body.String())
	}
	rec2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(rec2)
	cw2 := &captureWriter{ResponseWriter: c2.Writer}
	cw2.WriteHeader(http.StatusCreated)
	cw2.Write([]byte("world"))
	if cw2.status != http.StatusCreated {
		t.Errorf("status = %d, want 201", cw2.status)
	}
	if cw2.buf.String() != "world" {
		t.Errorf("buf = %q", cw2.buf.String())
	}
	if rec2.Code != http.StatusCreated {
		t.Errorf("underlying status = %d", rec2.Code)
	}
}

func TestMemoryIdempotencyStoreConcurrent(t *testing.T) {
	store := NewMemoryIdempotencyStore()
	const workers = 32
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		i := i
		go func() {
			defer wg.Done()
			scope := "POST /x " + string(rune('a'+i%4))
			key := "key-" + string(rune('0'+i%8))
			rec := &IdempotencyRecord{RequestHash: "h", Status: http.StatusCreated, Body: []byte("ok")}
			store.Put(scope, key, rec, time.Minute)
			_, _ = store.Get(scope, key)
			_ = store.PurgeExpired()
		}()
	}
	wg.Wait()
}

func TestMemoryIdempotencyStoreZeroTTLNoExpiry(t *testing.T) {
	store := NewMemoryIdempotencyStore()
	now := time.Unix(1000, 0)
	store.now = func() time.Time { return now }
	store.Put("s", "k", &IdempotencyRecord{Status: 200}, 0)
	now = now.Add(365 * 24 * time.Hour)
	if rec, ok := store.Get("s", "k"); !ok || rec.Status != 200 {
		t.Errorf("zero TTL entry should not expire: ok=%v rec=%+v", ok, rec)
	}
	if n := store.PurgeExpired(); n != 0 {
		t.Errorf("purged %d, want 0", n)
	}
	// 覆盖写入更新过期时间
	store.Put("s", "k", &IdempotencyRecord{Status: 201}, time.Hour)
	if rec, ok := store.Get("s", "k"); !ok || rec.Status != 201 {
		t.Errorf("overwrite failed: ok=%v rec=%+v", ok, rec)
	}
	now = now.Add(2 * time.Hour)
	if _, ok := store.Get("s", "k"); ok {
		t.Errorf("entry should expire after TTL")
	}
}

func TestCloneReplayHeaderDeepCopy(t *testing.T) {
	src := http.Header{"X-A": {"1", "2"}, "Content-Type": {"application/json"}}
	cp := cloneReplayHeader(src)
	cp.Set("X-A", "changed")
	if src.Get("X-A") != "1" {
		t.Errorf("source mutated: %v", src)
	}
	if len(cp.Values("X-A")) != 1 || cp.Get("Content-Type") != "application/json" {
		t.Errorf("copy = %v", cp)
	}
}
