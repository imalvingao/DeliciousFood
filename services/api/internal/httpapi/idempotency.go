package httpapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
)

// HeaderIdempotencyKey 是幂等键请求头（架构 §5.1）。
const HeaderIdempotencyKey = "Idempotency-Key"

// ResponseIdempotencyReplayed 表示本次响应来自幂等重放。
const ResponseIdempotencyReplayed = "X-Idempotency-Replayed"

// IdempotencyRecord 保存首次执行的响应快照，用于相同 (scope, key) + 相同请求体重放。
type IdempotencyRecord struct {
	RequestHash string
	Status      int
	Header      http.Header
	Body        []byte
}

// IdempotencyStore 保存幂等记录；实现须并发安全（生产由 Redis/DB 承载，T02 提供内存实现）。
type IdempotencyStore interface {
	// Get 返回未过期记录；不存在或已过期返回 (nil, false)。
	Get(scope, key string) (*IdempotencyRecord, bool)
	// Put 写入记录（同 key 已存在时由调用方保证仅在无冲突时调用）。
	Put(scope, key string, rec *IdempotencyRecord, ttl time.Duration)
}

type idempotencyEntry struct {
	rec       *IdempotencyRecord
	expiresAt time.Time
}

// MemoryIdempotencyStore 是进程内 TTL 幂等存储（单实例/测试用；集群部署时替换为共享存储）。
type MemoryIdempotencyStore struct {
	mu      sync.Mutex
	entries map[string]idempotencyEntry
	now     func() time.Time
}

// NewMemoryIdempotencyStore 创建内存幂等存储。
func NewMemoryIdempotencyStore() *MemoryIdempotencyStore {
	return &MemoryIdempotencyStore{entries: map[string]idempotencyEntry{}, now: time.Now}
}

func idemStoreKey(scope, key string) string { return scope + "\x00" + key }

// Get 实现 IdempotencyStore。
func (s *MemoryIdempotencyStore) Get(scope, key string) (*IdempotencyRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := idemStoreKey(scope, key)
	ent, ok := s.entries[k]
	if !ok {
		return nil, false
	}
	if !ent.expiresAt.IsZero() && !s.now().Before(ent.expiresAt) {
		delete(s.entries, k)
		return nil, false
	}
	return ent.rec, true
}

// Put 实现 IdempotencyStore。
func (s *MemoryIdempotencyStore) Put(scope, key string, rec *IdempotencyRecord, ttl time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var exp time.Time
	if ttl > 0 {
		exp = s.now().Add(ttl)
	}
	s.entries[idemStoreKey(scope, key)] = idempotencyEntry{rec: rec, expiresAt: exp}
}

// PurgeExpired 清理已过期记录并返回清理数量。
func (s *MemoryIdempotencyStore) PurgeExpired() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	n := 0
	for k, ent := range s.entries {
		if !ent.expiresAt.IsZero() && !now.Before(ent.expiresAt) {
			delete(s.entries, k)
			n++
		}
	}
	return n
}

// IdempotencyOptions 控制幂等中间件行为。
type IdempotencyOptions struct {
	Store IdempotencyStore
	// TTL 首次结果保留时长，默认 24h。
	TTL time.Duration
	// UserScope 返回当前用户 ID（纳入 scope，避免跨用户串用幂等键）；为空则使用匿名。
	UserScope func(c *gin.Context) string
}

const (
	ctxIdempotencyKey   = "multica.idempotency.key"
	ctxIdempotencyScope = "multica.idempotency.scope"
)

// IdempotencyKeyFrom 返回当前请求生效的幂等键（中间件解析后可用）。
func IdempotencyKeyFrom(c *gin.Context) string {
	if v, ok := c.Get(ctxIdempotencyKey); ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

// idempotentBody 供幂等中间件读取并回填请求体，以便后续 handler 正常解析 JSON。
func readAndRestoreBody(c *gin.Context) ([]byte, bool) {
	if c.Request.Body == nil {
		return nil, false
	}
	if c.Request.GetBody != nil {
		body, err := c.Request.GetBody()
		if err != nil {
			return nil, false
		}
		defer body.Close()
		b, _ := io.ReadAll(body)
		return b, true
	}
	b, _ := io.ReadAll(c.Request.Body)
	c.Request.Body = io.NopCloser(bytes.NewReader(b))
	return b, true
}

// extractIdempotencyKey 解析幂等键：优先 Idempotency-Key 请求头，其次 JSON 请求体 idempotency_key。
func extractIdempotencyKey(c *gin.Context) (key string, body []byte, hasBody bool) {
	key = strings.TrimSpace(c.GetHeader(HeaderIdempotencyKey))
	if key != "" {
		body, hasBody = readAndRestoreBody(c)
		return key, body, hasBody
	}
	body, hasBody = readAndRestoreBody(c)
	if !hasBody || len(bytes.TrimSpace(body)) == 0 {
		return "", nil, false
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(body, &obj); err != nil {
		return "", body, hasBody
	}
	raw, ok := obj["idempotency_key"]
	if !ok {
		return "", body, hasBody
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", body, hasBody
	}
	return strings.TrimSpace(s), body, hasBody
}

// canonicalRequestHash 对请求体做语义哈希：JSON 对象按键排序后哈希（等价空白/键序不同视为同一请求）。
func canonicalRequestHash(method, route string, body []byte) string {
	h := sha256.New()
	h.Write([]byte(method))
	h.Write([]byte(" "))
	h.Write([]byte(route))
	h.Write([]byte("\n"))
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) > 0 {
		var v any
		dec := json.NewDecoder(bytes.NewReader(trimmed))
		dec.UseNumber()
		if err := dec.Decode(&v); err == nil {
			// 归一化后重新序列化（encoding/json 对 map 键排序输出）。
			if norm, err := json.Marshal(v); err == nil {
				h.Write(norm)
			} else {
				h.Write(trimmed)
			}
		} else {
			h.Write(trimmed)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// captureWriter 记录下游 handler 写出的状态码/响应头/响应体，供幂等存储。
type captureWriter struct {
	gin.ResponseWriter
	status int
	buf    bytes.Buffer
}

func (w *captureWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *captureWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	w.buf.Write(b)
	return w.ResponseWriter.Write(b)
}

func (w *captureWriter) WriteString(s string) (int, error) {
	return w.Write([]byte(s))
}

func cloneReplayHeader(src http.Header) http.Header {
	dst := http.Header{}
	for k, vs := range src {
		for _, v := range vs {
			dst.Add(k, v)
		}
	}
	return dst
}

// Idempotency 幂等中间件骨架（架构 §5.1）：
//   - 仅对写方法（POST/PUT/PATCH/DELETE）且携带 Idempotency-Key 头或 body.idempotency_key 的请求生效；
//   - 按 (scope=method+route+user, key) 记录首次响应；相同 key + 相同请求体重放首次结果（带 X-Idempotency-Replayed: true）；
//   - 相同 key + 不同请求体返回 409 IDEMPOTENCY_CONFLICT；
//   - 仅缓存 2xx 成功结果；错误响应与 5xx 不缓存，允许客户端重试。
func Idempotency(opts IdempotencyOptions) gin.HandlerFunc {
	store := opts.Store
	if store == nil {
		store = NewMemoryIdempotencyStore()
	}
	ttl := opts.TTL
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	return func(c *gin.Context) {
		switch c.Request.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		default:
			c.Next()
			return
		}
		route := c.FullPath()
		if route == "" {
			c.Next()
			return
		}
		key, body, _ := extractIdempotencyKey(c)
		if key == "" {
			c.Next()
			return
		}
		if len(key) > 128 {
			respondError(c, ValidationFailed("幂等键过长（最多 128 字符）", FieldError{Field: HeaderIdempotencyKey, Message: "长度不能超过 128"}))
			return
		}
		user := ""
		if opts.UserScope != nil {
			user = opts.UserScope(c)
		}
		scope := c.Request.Method + " " + route + " " + user
		reqHash := canonicalRequestHash(c.Request.Method, route, body)

		if rec, ok := store.Get(scope, key); ok {
			if rec.RequestHash != reqHash {
				respondError(c, apperr.IdempotencyConflict(""))
				return
			}
			for hk, vs := range rec.Header {
				if strings.EqualFold(hk, "Content-Length") {
					continue
				}
				for _, v := range vs {
					c.Writer.Header().Add(hk, v)
				}
			}
			c.Header(ResponseIdempotencyReplayed, "true")
			c.Header(HeaderRequestID, RequestIDFrom(c))
			c.AbortWithStatus(rec.Status)
			_, _ = c.Writer.Write(rec.Body)
			return
		}

		c.Set(ctxIdempotencyKey, key)
		c.Set(ctxIdempotencyScope, scope)

		cw := &captureWriter{ResponseWriter: c.Writer}
		c.Writer = cw
		c.Next()
		c.Writer = cw.ResponseWriter

		status := cw.status
		if status == 0 {
			status = c.Writer.Status()
		}
		// 仅缓存成功结果（2xx）：错误响应（含其 request_id）不缓存，避免重放时 request_id 与响应头不一致；
		// 5xx 亦不缓存以便客户端重试。
		if status >= 200 && status < 300 {
			hdr := cloneReplayHeader(cw.Header())
			hdr.Del(HeaderRequestID)
			hdr.Del("Date")
			hdr.Del("Content-Length")
			store.Put(scope, key, &IdempotencyRecord{
				RequestHash: reqHash,
				Status:      status,
				Header:      hdr,
				Body:        append([]byte(nil), cw.buf.Bytes()...),
			}, ttl)
		}
	}
}
