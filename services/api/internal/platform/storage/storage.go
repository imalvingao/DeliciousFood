// Package storage 提供对象存储抽象（BlobStore: local|s3，预签名 URL）与内容校验。
//
// 设计（架构 §4.4、§6.4、§8.1）：
//   - 媒体上传采用「服务端签发上传地址 → 客户端直传 → 服务端 complete 校验」流程；
//   - 预签名 URL 包含 key、过期时间、声明的大小/MIME 与 HMAC-SHA256 签名（有效期 15 分钟）；
//   - 首期默认使用 local 实现（本地文件系统根目录 BLOB_DIR），s3 仅保留适配器骨架，
//     未配置凭据/未接入真实 SDK 时返回 DEPENDENCY_UNAVAILABLE（不静默降级为成功）。
package storage

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
)

// PresignTTL 是上传预签名地址有效期（架构 §4.4：15 分钟）。
const PresignTTL = 15 * time.Minute

// ObjectInfo 是对象存储中的对象元信息（complete 校验时由存储层计算）。
type ObjectInfo struct {
	Key       string
	Size      int64
	MimeType  string
	SHA256    string
	UpdatedAt time.Time
}

// PresignResult 是预签名上传地址。
type PresignResult struct {
	UploadURL string
	Method    string
	Headers   map[string]string
	ExpiresAt time.Time
}

// BlobStore 是对象存储抽象。
type BlobStore interface {
	// PresignPut 生成直传上传地址（有效期内可 PUT 到 Key）。
	PresignPut(ctx context.Context, key, mimeType string, sizeBytes int64, ttl time.Duration) (PresignResult, error)
	// Stat 返回对象元信息（含服务端计算的 SHA-256 与大小）；对象不存在返回 ErrObjectNotFound。
	Stat(ctx context.Context, key string) (ObjectInfo, error)
	// Put 写入对象（本地实现用于测试/服务端写入）。
	Put(ctx context.Context, key, mimeType string, data []byte) (ObjectInfo, error)
	// Delete 删除对象；对象不存在视为成功。
	Delete(ctx context.Context, key string) error
	// PublicURL 返回对象的可访问 URL。
	PublicURL(key string) string
}

// ErrObjectNotFound 表示对象不存在。
var ErrObjectNotFound = errors.New("storage: object not found")

// LocalStore 是基于本地文件系统的对象存储实现（BLOB_STORE=local）。
type LocalStore struct {
	root   string
	secret []byte
	base   string
}

// NewLocalStore 构造本地对象存储。root 为存储根目录；secret 用于 HMAC 签名；
// baseURL 为对外地址前缀（用于拼装 UploadURL/PublicURL）。
func NewLocalStore(root, secret, baseURL string) *LocalStore {
	if strings.TrimSpace(root) == "" {
		root = filepath.Join(os.TempDir(), "deliciousfood-blobs")
	}
	if strings.TrimSpace(secret) == "" {
		secret = "dev-blob-sign-secret"
	}
	return &LocalStore{
		root:   filepath.Clean(root),
		secret: []byte(secret),
		base:   strings.TrimRight(strings.TrimSpace(baseURL), "/"),
	}
}

// Root 返回存储根目录（测试/运维诊断用）。
func (s *LocalStore) Root() string { return s.root }

// cleanKey 校验并规范化存储 Key：拒绝绝对路径与 .. 越界。
func cleanKey(key string) (string, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return "", fmt.Errorf("storage: key 为空")
	}
	key = strings.ReplaceAll(key, "\\", "/")
	if strings.HasPrefix(key, "/") || strings.Contains(key, "..") {
		return "", fmt.Errorf("storage: 非法 key: %q", key)
	}
	clean := path.Clean(key)
	if clean == "." || clean == "" || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("storage: 非法 key: %q", key)
	}
	return clean, nil
}

func (s *LocalStore) fullPath(key string) (string, error) {
	clean, err := cleanKey(key)
	if err != nil {
		return "", err
	}
	return filepath.Join(s.root, filepath.FromSlash(clean)), nil
}

// Sign 生成对象 key 的 HMAC-SHA256 十六进制签名（用于本地直传 URL 校验）。
func (s *LocalStore) Sign(key, mimeType string, sizeBytes int64, expUnix int64) string {
	mac := hmac.New(sha256.New, s.secret)
	fmt.Fprintf(mac, "%s\n%s\n%d\n%d", key, mimeType, sizeBytes, expUnix)
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifyPutURL 校验预签名上传 URL 的签名与有效期（exp 为 Unix 秒）。
func (s *LocalStore) VerifyPutURL(key, mimeType string, sizeBytes int64, expUnix int64, sig string, now time.Time) bool {
	if sig == "" {
		return false
	}
	if now.Unix() > expUnix {
		return false
	}
	expected := s.Sign(key, mimeType, sizeBytes, expUnix)
	return hmac.Equal([]byte(sig), []byte(expected))
}

// PresignPut 生成 15 分钟有效的直传地址（默认 ttl=PresignTTL）。
func (s *LocalStore) PresignPut(_ context.Context, key, mimeType string, sizeBytes int64, ttl time.Duration) (PresignResult, error) {
	clean, err := cleanKey(key)
	if err != nil {
		return PresignResult{}, apperr.Validation("存储 key 非法")
	}
	if ttl <= 0 {
		ttl = PresignTTL
	}
	exp := time.Now().UTC().Add(ttl)
	expUnix := exp.Unix()
	sig := s.Sign(clean, mimeType, sizeBytes, expUnix)
	q := url.Values{}
	q.Set("exp", fmt.Sprintf("%d", expUnix))
	q.Set("mime", mimeType)
	q.Set("size", fmt.Sprintf("%d", sizeBytes))
	q.Set("sig", sig)
	uploadURL := "/v1/media/local/" + clean + "?" + q.Encode()
	if s.base != "" {
		uploadURL = s.base + uploadURL
	}
	return PresignResult{
		UploadURL: uploadURL,
		Method:    "PUT",
		Headers: map[string]string{
			"Content-Type": mimeType,
		},
		ExpiresAt: exp,
	}, nil
}

// PublicURL 返回对象的公开访问地址（由 PUBLIC_BASE_URL + /media/<key> 构成）。
func (s *LocalStore) PublicURL(key string) string {
	clean, err := cleanKey(key)
	if err != nil {
		return ""
	}
	rel := "/media/" + clean
	if s.base != "" {
		return s.base + rel
	}
	return rel
}

// Put 写入对象并返回元信息（mimeType 为空时按扩展名回退 application/octet-stream）。
func (s *LocalStore) Put(_ context.Context, key, mimeType string, data []byte) (ObjectInfo, error) {
	p, err := s.fullPath(key)
	if err != nil {
		return ObjectInfo{}, apperr.Validation("存储 key 非法")
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return ObjectInfo{}, apperr.DependencyUnavailable("对象存储不可用")
	}
	if err := os.WriteFile(p, data, 0o644); err != nil {
		return ObjectInfo{}, apperr.DependencyUnavailable("对象存储不可用")
	}
	if strings.TrimSpace(mimeType) == "" {
		mimeType = "application/octet-stream"
	}
	sum := sha256.Sum256(data)
	return ObjectInfo{
		Key:       key,
		Size:      int64(len(data)),
		MimeType:  mimeType,
		SHA256:    hex.EncodeToString(sum[:]),
		UpdatedAt: time.Now().UTC(),
	}, nil
}

// DetectMime 依据文件内容嗅探 MIME（前 512 字节）；无法判定时回退扩展名推断。
func DetectMime(data []byte, key string) string {
	head := data
	if len(head) > 512 {
		head = head[:512]
	}
	sniffed := ""
	if len(head) > 0 {
		sniffed = normalizeMime(http.DetectContentType(head))
	}
	switch sniffed {
	case "", "application/octet-stream", "text/plain", "application/zip":
		return MimeFromExt(path.Ext(key))
	default:
		return sniffed
	}
}

func normalizeMime(m string) string {
	if i := strings.Index(m, ";"); i >= 0 {
		m = strings.TrimSpace(m[:i])
	}
	return strings.ToLower(strings.TrimSpace(m))
}

// Stat 读取对象并计算大小、嗅探 MIME 与 SHA-256；对象不存在返回 ErrObjectNotFound。
func (s *LocalStore) Stat(_ context.Context, key string) (ObjectInfo, error) {
	p, err := s.fullPath(key)
	if err != nil {
		return ObjectInfo{}, ErrObjectNotFound
	}
	st, err := os.Stat(p)
	if errors.Is(err, os.ErrNotExist) {
		return ObjectInfo{}, ErrObjectNotFound
	}
	if err != nil {
		return ObjectInfo{}, apperr.DependencyUnavailable("对象存储不可用")
	}
	if st.IsDir() {
		return ObjectInfo{}, ErrObjectNotFound
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return ObjectInfo{}, apperr.DependencyUnavailable("对象存储不可用")
	}
	sum := sha256.Sum256(data)
	return ObjectInfo{
		Key:       key,
		Size:      st.Size(),
		MimeType:  DetectMime(data, p),
		SHA256:    hex.EncodeToString(sum[:]),
		UpdatedAt: st.ModTime().UTC(),
	}, nil
}

// Get 读取对象内容（本地直传与媒体访问路由使用）；对象不存在返回 ErrObjectNotFound。
func (s *LocalStore) Get(_ context.Context, key string) ([]byte, string, error) {
	p, err := s.fullPath(key)
	if err != nil {
		return nil, "", ErrObjectNotFound
	}
	st, err := os.Stat(p)
	if errors.Is(err, os.ErrNotExist) || (err == nil && st.IsDir()) {
		return nil, "", ErrObjectNotFound
	}
	if err != nil {
		return nil, "", apperr.DependencyUnavailable("对象存储不可用")
	}
	data, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, "", ErrObjectNotFound
		}
		return nil, "", apperr.DependencyUnavailable("对象存储不可用")
	}
	return data, DetectMime(data, p), nil
}

// Delete 删除对象（不存在视为成功）。
func (s *LocalStore) Delete(_ context.Context, key string) error {
	p, err := s.fullPath(key)
	if err != nil {
		return nil
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return apperr.DependencyUnavailable("对象存储不可用")
	}
	return nil
}

// MimeFromExt 按扩展名推断 MIME（complete 无声明 MIME 时的回退）。
func MimeFromExt(ext string) string {
	switch strings.ToLower(ext) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".heic":
		return "image/heic"
	case ".mp4":
		return "video/mp4"
	case ".mov":
		return "video/quicktime"
	case ".webm":
		return "video/webm"
	default:
		return "application/octet-stream"
	}
}

// S3Store 是 s3 对象存储的适配器骨架（首期未接入真实 SDK）。
// 所有方法返回 DEPENDENCY_UNAVAILABLE（503），由上层映射为统一错误体。
type S3Store struct {
	Endpoint  string
	Bucket    string
	AccessKey string
	SecretKey string
	BaseURL   string
}

// NewS3Store 构造 S3 适配器骨架。
func NewS3Store(endpoint, bucket, accessKey, secretKey, baseURL string) *S3Store {
	return &S3Store{Endpoint: endpoint, Bucket: bucket, AccessKey: accessKey, SecretKey: secretKey, BaseURL: baseURL}
}

func s3Unavailable() *apperr.E {
	return apperr.DependencyUnavailable("S3 对象存储适配器尚未接入").WithDetails(map[string]any{"store": "s3"})
}

// PresignPut 实现 BlobStore；骨架返回 503。
func (s *S3Store) PresignPut(context.Context, string, string, int64, time.Duration) (PresignResult, error) {
	return PresignResult{}, s3Unavailable()
}

// Stat 实现 BlobStore；骨架返回 503。
func (s *S3Store) Stat(context.Context, string) (ObjectInfo, error) {
	return ObjectInfo{}, s3Unavailable()
}

// Put 实现 BlobStore；骨架返回 503。
func (s *S3Store) Put(context.Context, string, string, []byte) (ObjectInfo, error) {
	return ObjectInfo{}, s3Unavailable()
}

// Delete 实现 BlobStore；骨架返回 503。
func (s *S3Store) Delete(context.Context, string) error { return s3Unavailable() }

// PublicURL 返回按约定拼装的公开地址（未真实上传前不可访问）。
func (s *S3Store) PublicURL(key string) string {
	clean, err := cleanKey(key)
	if err != nil {
		return ""
	}
	base := strings.TrimRight(s.BaseURL, "/")
	if base == "" {
		base = strings.TrimRight(s.Endpoint, "/")
		if s.Bucket != "" {
			base = base + "/" + s.Bucket
		}
	}
	return base + "/" + clean
}

// SignShareToken 生成分享令牌：payload 为 JSON 主体，返回 base64url(payload).base64url(hs256)。
// 令牌自包含 {merchant_id, session_id?, content_id?, sharer_ref, channel, source, exp}，
// 不可逆推用户（sharer_ref 为哈希）。
func SignShareToken(secret string, payload map[string]any) (string, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("storage: 分享令牌序列化失败: %w", err)
	}
	body := base64URLEncode(raw)
	sig := shareSign(secret, body)
	return body + "." + sig, nil
}

// ParseShareToken 校验并解析分享令牌；签名不符/结构非法/已过期返回 ok=false。
func ParseShareToken(secret, token string, now time.Time) (map[string]any, bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return nil, false
	}
	expected := shareSign(secret, parts[0])
	if !hmac.Equal([]byte(parts[1]), []byte(expected)) {
		return nil, false
	}
	raw, err := base64URLDecode(parts[0])
	if err != nil {
		return nil, false
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, false
	}
	if exp, ok := payload["exp"].(float64); ok {
		if now.Unix() > int64(exp) {
			return nil, false
		}
	} else {
		return nil, false
	}
	return payload, true
}
