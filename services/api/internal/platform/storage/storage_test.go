package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
)

func TestLocalStorePresignAndVerify(t *testing.T) {
	s := NewLocalStore(t.TempDir(), "unit-secret", "https://api.example.test/")
	ctx := context.Background()

	res, err := s.PresignPut(ctx, "media/m1/a/pic.png", "image/png", 123, 0)
	if err != nil {
		t.Fatalf("PresignPut: %v", err)
	}
	if res.Method != "PUT" {
		t.Errorf("Method = %q, want PUT", res.Method)
	}
	if res.Headers["Content-Type"] != "image/png" {
		t.Errorf("Content-Type header = %q", res.Headers["Content-Type"])
	}
	if !strings.HasPrefix(res.UploadURL, "https://api.example.test/v1/media/local/media/m1/a/pic.png?") {
		t.Errorf("UploadURL = %q", res.UploadURL)
	}
	// 默认 TTL 15 分钟
	delta := time.Until(res.ExpiresAt)
	if delta <= 14*time.Minute || delta > 15*time.Minute+time.Second {
		t.Errorf("ExpiresAt delta = %v, want ~15m", delta)
	}

	u, err := url.Parse(res.UploadURL)
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}
	q := u.Query()
	expStr := q.Get("exp")
	if q.Get("mime") != "image/png" || q.Get("size") != "123" {
		t.Errorf("query = %v", q)
	}
	sig := q.Get("sig")
	if sig == "" || sig != s.Sign("media/m1/a/pic.png", "image/png", 123, res.ExpiresAt.Unix()) {
		t.Errorf("signature mismatch")
	}

	var expUnix int64
	if _, err := fmtSscan(expStr, &expUnix); err != nil {
		t.Fatalf("exp parse: %v", err)
	}
	if !s.VerifyPutURL("media/m1/a/pic.png", "image/png", 123, expUnix, sig, res.ExpiresAt.Add(-time.Second)) {
		t.Errorf("VerifyPutURL should pass before expiry")
	}
	if s.VerifyPutURL("media/m1/a/pic.png", "image/png", 123, expUnix, sig, res.ExpiresAt.Add(time.Second)) {
		t.Errorf("VerifyPutURL should fail after expiry")
	}
	if s.VerifyPutURL("media/m1/a/other.png", "image/png", 123, expUnix, sig, time.Now()) {
		t.Errorf("VerifyPutURL should fail for different key")
	}
	if s.VerifyPutURL("media/m1/a/pic.png", "image/jpeg", 123, expUnix, sig, time.Now()) {
		t.Errorf("VerifyPutURL should fail for different mime")
	}
	if s.VerifyPutURL("media/m1/a/pic.png", "image/png", 124, expUnix, sig, time.Now()) {
		t.Errorf("VerifyPutURL should fail for different size")
	}
	if s.VerifyPutURL("media/m1/a/pic.png", "image/png", 123, expUnix, "tampered", time.Now()) {
		t.Errorf("VerifyPutURL should fail for tampered sig")
	}
}

func TestLocalStorePutStatDelete(t *testing.T) {
	root := t.TempDir()
	s := NewLocalStore(root, "unit-secret", "https://api.example.test")
	ctx := context.Background()
	data := []byte("hello-media-bytes")
	sum := sha256.Sum256(data)
	wantSum := hex.EncodeToString(sum[:])

	info, err := s.Put(ctx, "media/m1/pic.png", "image/png", data)
	if err != nil {
		t.Fatalf("Put: %v", err)
	}
	if info.Size != int64(len(data)) || info.SHA256 != wantSum || info.MimeType != "image/png" {
		t.Errorf("Put info = %+v", info)
	}

	st, err := s.Stat(ctx, "media/m1/pic.png")
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if st.Size != int64(len(data)) || st.SHA256 != wantSum {
		t.Errorf("Stat = %+v", st)
	}
	if st.MimeType != "image/png" {
		t.Errorf("Stat MimeType = %q", st.MimeType)
	}
	if s.PublicURL("media/m1/pic.png") != "https://api.example.test/media/media/m1/pic.png" {
		t.Errorf("PublicURL = %q", s.PublicURL("media/m1/pic.png"))
	}

	// 不存在
	if _, err := s.Stat(ctx, "media/m1/none.png"); !errors.Is(err, ErrObjectNotFound) {
		t.Errorf("Stat missing err = %v, want ErrObjectNotFound", err)
	}
	// 删除（幂等）
	if err := s.Delete(ctx, "media/m1/pic.png"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := s.Delete(ctx, "media/m1/pic.png"); err != nil {
		t.Errorf("Delete missing should succeed, got %v", err)
	}
	if _, err := s.Stat(ctx, "media/m1/pic.png"); !errors.Is(err, ErrObjectNotFound) {
		t.Errorf("Stat after delete err = %v", err)
	}
	// 路径越界
	if _, err := s.Put(ctx, "../escape.txt", "text/plain", []byte("x")); err == nil {
		t.Errorf("Put with .. should be rejected")
	}
	if _, err := s.PresignPut(ctx, "/abs/path", "image/png", 1, 0); err == nil {
		t.Errorf("PresignPut with abs path should be rejected")
	}
	if s.PublicURL("../escape") != "" {
		t.Errorf("PublicURL traversal should be empty")
	}
}

func TestS3StoreStubUnavailable(t *testing.T) {
	s := NewS3Store("https://s3.example.test", "bucket", "ak", "sk", "")
	ctx := context.Background()
	if _, err := s.PresignPut(ctx, "k", "image/png", 1, 0); codeOf(err) != apperr.CodeDependencyUnavailable {
		t.Errorf("PresignPut code = %q, want %q", codeOf(err), apperr.CodeDependencyUnavailable)
	}
	if _, err := s.Stat(ctx, "k"); codeOf(err) != apperr.CodeDependencyUnavailable {
		t.Errorf("Stat code = %q", codeOf(err))
	}
	if _, err := s.Put(ctx, "k", "image/png", nil); codeOf(err) != apperr.CodeDependencyUnavailable {
		t.Errorf("Put code = %q", codeOf(err))
	}
	if err := s.Delete(ctx, "k"); codeOf(err) != apperr.CodeDependencyUnavailable {
		t.Errorf("Delete code = %q", codeOf(err))
	}
	if got := s.PublicURL("a/b.png"); got != "https://s3.example.test/bucket/a/b.png" {
		t.Errorf("PublicURL = %q", got)
	}
}

func TestShareTokenSignAndParse(t *testing.T) {
	secret := "share-secret"
	now := time.Unix(1_800_000_000, 0)
	tok, err := SignShareToken(secret, map[string]any{
		"mid": "m1", "rid": "abc", "ch": "wechat", "source": "share_card", "exp": now.Add(time.Hour).Unix(),
	})
	if err != nil {
		t.Fatalf("SignShareToken: %v", err)
	}
	payload, ok := ParseShareToken(secret, tok, now)
	if !ok {
		t.Fatalf("ParseShareToken should succeed")
	}
	if payload["mid"] != "m1" || payload["rid"] != "abc" || payload["source"] != "share_card" {
		t.Errorf("payload = %v", payload)
	}
	// 过期
	if _, ok := ParseShareToken(secret, tok, now.Add(2*time.Hour)); ok {
		t.Errorf("expired token should fail")
	}
	// 篡改
	if _, ok := ParseShareToken(secret, tok+"x", now); ok {
		t.Errorf("tampered token should fail")
	}
	if _, ok := ParseShareToken("other-secret", tok, now); ok {
		t.Errorf("wrong secret should fail")
	}
	if _, ok := ParseShareToken(secret, "not-a-token", now); ok {
		t.Errorf("malformed token should fail")
	}
}

func codeOf(err error) string {
	if e := apperr.From(err); e != nil {
		return e.Code
	}
	return ""
}

// fmtSscan 避免为单测引入额外依赖。
func fmtSscan(s string, out *int64) (int, error) {
	var n int64
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, errors.New("not a number")
		}
		n = n*10 + int64(s[i]-'0')
	}
	*out = n
	return 1, nil
}

func TestDetectMimeAndGet(t *testing.T) {
	png := append([]byte("\x89PNG\r\n\x1a\n"), []byte("payload")...)
	if got := DetectMime(png, "media/a/pic"); got != "image/png" {
		t.Errorf("DetectMime png = %q", got)
	}
	if got := DetectMime([]byte("plain text content"), "media/a/readme"); got != "application/octet-stream" {
		t.Errorf("DetectMime text no ext = %q", got)
	}
	if got := DetectMime([]byte("not a known binary"), "media/a/x.png"); got != "image/png" {
		t.Errorf("DetectMime fallback ext = %q", got)
	}

	s := NewLocalStore(t.TempDir(), "sec", "")
	ctx := context.Background()
	if _, err := s.Put(ctx, "media/m/a.png", "image/png", png); err != nil {
		t.Fatalf("Put: %v", err)
	}
	data, mime, err := s.Get(ctx, "media/m/a.png")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if string(data) != string(png) || mime != "image/png" {
		t.Errorf("Get 返回异常: mime=%q len=%d", mime, len(data))
	}
	if _, _, err := s.Get(ctx, "media/m/none.png"); !errors.Is(err, ErrObjectNotFound) {
		t.Errorf("Get missing err=%v want ErrObjectNotFound", err)
	}
	if _, _, err := s.Get(ctx, "../escape"); err == nil {
		t.Errorf("Get 越界路径应报错")
	}
}
