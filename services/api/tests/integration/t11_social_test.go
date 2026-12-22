package integration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/imalvingao/DeliciousFood/services/api/internal/app"
	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/authz"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/featureflag"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/pilot"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/storage"
)

const t11PublicBase = "https://api.test.local"

// t11Env 聚合 T11 集成测试依赖：在 T10 全量夹具基础上替换为挂载本地对象存储路由的 Router。
type t11Env struct {
	*t10Env
	local *storage.LocalStore
	cust2 string
}

func t11Setup(t *testing.T) *t11Env {
	t.Helper()
	base := t10Setup(t)
	resolver := featureflag.NewResolver(base.gdb, nil)
	srv := app.NewServer(app.ServerDeps{
		DB:            base.gdb,
		Clock:         base.clk,
		AppEnv:        "test",
		TokenSecret:   t10TokenSecret,
		FeatureFlags:  resolver,
		BlobDir:       t.TempDir(),
		PublicBaseURL: t11PublicBase,
	})
	local, ok := srv.BlobStore().(*storage.LocalStore)
	if !ok || local == nil {
		t.Fatalf("默认对象存储应为 LocalStore")
	}
	base.f.router = httpapi.NewRouter(httpapi.Deps{
		DB:           base.gdb,
		Server:       srv,
		Auth:         app.NewSessionResolver(base.gdb),
		Authorizer:   authz.NewDBAuthorizer(base.gdb),
		FeatureFlags: resolver,
		Pilot:        pilot.NewChecker(base.gdb, resolver),
		Audit:        base.gdb,
		BlobStore:    srv.BlobStore(),
	})
	// 第二位顾客（非订单所有人 / 第二评价人与投票人）。
	cust2 := ouNewID(t, base.gdb)
	mustExec(t, base.gdb, `INSERT INTO user (id, status, display_name, created_at, updated_at) VALUES (?, 'active', 'TEST_顾客二', ?, ?)`, cust2, t09Fixed, t09Fixed)
	t05IssueToken(t, base.gdb, cust2, "TEST_T11_TOK_CUST2", "customer")
	base.f.tokens["customer2"] = "TEST_T11_TOK_CUST2"
	return &t11Env{t10Env: base, local: local, cust2: cust2}
}

// redeemedBooking 走完 下单→mock 支付→商户确认→核销，返回已核销订单 ID 与订单号。
func (e *t11Env) redeemedBooking(t *testing.T, key string) (string, string) {
	t.Helper()
	pub := e.newSession(t, 3800, 5, 3)
	resp := e.createAndPay(t, pub, 1, key)
	w := e.f.do(t, "POST", "/v1/merchant/orders/"+resp.Booking.ID+"/confirm", e.f.tokens["owner"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "商户确认订单 "+key)
	w = e.f.do(t, "POST", "/v1/bookings/"+resp.Booking.ID+"/redeem", e.f.tokens["staff"], `{"code":"TEST_T11_REDEEM"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "核销订单 "+key)
	return resp.Booking.ID, resp.Booking.BookingNo
}

type t11UploadResp struct {
	MediaID   string            `json:"media_id"`
	UploadURL string            `json:"upload_url"`
	Method    string            `json:"method"`
	Headers   map[string]string `json:"headers"`
	ExpiresAt time.Time         `json:"expires_at"`
}

type t11MediaResp struct {
	ID          string    `json:"id"`
	MediaType   string    `json:"media_type"`
	URL         string    `json:"url"`
	Status      string    `json:"status"`
	MimeType    *string   `json:"mime_type"`
	SizeBytes   *int      `json:"size_bytes"`
	MerchantID  *string   `json:"merchant_id"`
	OwnerUserID *string   `json:"owner_user_id"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type t11ContentResp struct {
	ID           string     `json:"id"`
	MerchantID   string     `json:"merchant_id"`
	AuthorUserID string     `json:"author_user_id"`
	Type         string     `json:"type"`
	Title        string     `json:"title"`
	Body         *string    `json:"body"`
	ReviewStatus string     `json:"review_status"`
	PublishedAt  *time.Time `json:"published_at"`
	MediaURLs    *[]string  `json:"media_urls"`
	Tags         *[]string  `json:"tags"`
	CreatedAt    time.Time  `json:"created_at"`
	Stats        *struct {
		Likes  *int `json:"likes"`
		Shares *int `json:"shares"`
		Views  *int `json:"views"`
	} `json:"stats"`
}

type t11ModerationResp struct {
	ID             string     `json:"id"`
	TargetType     string     `json:"target_type"`
	TargetID       string     `json:"target_id"`
	ReporterID     *string    `json:"reporter_id"`
	Reason         *string    `json:"reason"`
	Status         string     `json:"status"`
	Resolution     *string    `json:"resolution"`
	ResolutionNote *string    `json:"resolution_note"`
	ResolvedBy     *string    `json:"resolved_by"`
	ResolvedAt     *time.Time `json:"resolved_at"`
	CreatedAt      time.Time  `json:"created_at"`
}

type t11ReviewResp struct {
	ID         string     `json:"id"`
	BookingID  string     `json:"booking_id"`
	MerchantID string     `json:"merchant_id"`
	UserID     string     `json:"user_id"`
	Rating     int        `json:"rating"`
	Content    *string    `json:"content"`
	Images     *[]string  `json:"images"`
	Status     string     `json:"status"`
	Reply      *string    `json:"reply"`
	RepliedAt  *time.Time `json:"replied_at"`
	CreatedAt  time.Time  `json:"created_at"`
}

type t11ReactionResp struct {
	Count   int    `json:"count"`
	Reacted bool   `json:"reacted"`
	Target  string `json:"target_id"`
	Type    string `json:"type"`
}

type t11IdeaResp struct {
	ID             string     `json:"id"`
	MerchantID     string     `json:"merchant_id"`
	AuthorUserID   string     `json:"author_user_id"`
	Title          string     `json:"title"`
	Description    *string    `json:"description"`
	Status         string     `json:"status"`
	MerchantReply  *string    `json:"merchant_reply"`
	ReplyAt        *time.Time `json:"reply_at"`
	LaunchedDishID *string    `json:"launched_dish_id"`
	ConsentRecord  *string    `json:"consent_record"`
	VoteCount      *int       `json:"vote_count"`
	CommentCount   *int       `json:"comment_count"`
	VotedByMe      *bool      `json:"voted_by_me"`
	CreatedAt      time.Time  `json:"created_at"`
}

type t11CommentResp struct {
	ID       string  `json:"id"`
	IdeaID   string  `json:"idea_id"`
	UserID   string  `json:"user_id"`
	ParentID *string `json:"parent_id"`
	Content  string  `json:"content"`
}

type t11ShareCardResp struct {
	Token      string    `json:"token"`
	ExpiresAt  time.Time `json:"expires_at"`
	ImageURL   *string   `json:"image_url"`
	LandingURL string    `json:"landing_url"`
	MerchantID string    `json:"merchant_id"`
	SessionID  *string   `json:"session_id"`
}

type t11ShareResolveResp struct {
	Valid       bool                   `json:"valid"`
	MerchantID  *string                `json:"merchant_id"`
	SessionID   *string                `json:"session_id"`
	ContentID   *string                `json:"content_id"`
	Attribution map[string]interface{} `json:"attribution"`
}

type t11AcceptedResp struct {
	JobID  string `json:"job_id"`
	Status string `json:"status"`
}

func t11JSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func t11FindContent(t *testing.T, items []t11ContentResp, id string) *t11ContentResp {
	t.Helper()
	for i := range items {
		if items[i].ID == id {
			return &items[i]
		}
	}
	return nil
}

// TestT11MediaAndContentFlow 覆盖媒体预签名直传/完成校验与内容发布审核链路。
func TestT11MediaAndContentFlow(t *testing.T) {
	e := t11Setup(t)
	f := e.f
	gdb := e.gdb
	owner := f.tokens["owner"]

	// ---- 媒体：申请上传地址（权限、校验、15 分钟有效期） ----
	payload := append([]byte("\x89PNG\r\n\x1a\n"), []byte("TEST_T11_PNG_PAYLOAD_0123456789")...)
	sum := sha256.Sum256(payload)
	hash := hex.EncodeToString(sum[:])

	upBody := fmt.Sprintf(`{"filename":"TEST_封面 图.png","media_type":"image","mime_type":"image/png","size_bytes":%d}`, len(payload))
	w := f.do(t, "POST", "/v1/merchant/media/upload-url", owner, upBody, nil)
	t09ExpectOK(t, w, http.StatusOK, "申请媒体上传地址")
	up := t09Decode[t11UploadResp](t, w, "申请媒体上传地址")
	if len(up.MediaID) != 26 || up.Method != "PUT" || !strings.HasPrefix(up.UploadURL, t11PublicBase+"/v1/media/local/") {
		t.Fatalf("上传地址响应异常: %+v", up)
	}
	if up.Headers["Content-Type"] != "image/png" {
		t.Errorf("上传请求头 Content-Type=%q", up.Headers["Content-Type"])
	}
	delta := time.Until(up.ExpiresAt)
	if delta <= 14*time.Minute || delta > 16*time.Minute {
		t.Errorf("预签名地址有效期异常 delta=%v", delta)
	}
	mediaID := up.MediaID
	key := t09QueryStr(t, gdb, "SELECT storage_key AS v FROM media_asset WHERE id = ?", mediaID)
	if !strings.Contains(key, "media/"+f.merchantID+"/"+mediaID+"/") || strings.Contains(key, " ") {
		t.Errorf("storage_key 不安全或归属异常: %q", key)
	}
	t09Equal(t, "DB media 初始状态", t09QueryStr(t, gdb, "SELECT status AS v FROM media_asset WHERE id = ?", mediaID), "uploading")
	t09Equal(t, "DB media owner", t09QueryStr(t, gdb, "SELECT owner_user_id AS v FROM media_asset WHERE id = ?", mediaID), f.ownerID)

	// 非法上传参数
	w = f.do(t, "POST", "/v1/merchant/media/upload-url", owner, `{"filename":"x.svg","media_type":"image","mime_type":"image/svg+xml","size_bytes":10}`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "不支持的图片 MIME")
	w = f.do(t, "POST", "/v1/merchant/media/upload-url", owner, `{"filename":"a.mp3","media_type":"audio","mime_type":"audio/mpeg","size_bytes":10}`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "非法 media_type")
	w = f.do(t, "POST", "/v1/merchant/media/upload-url", owner, `{"filename":"a.png","media_type":"image","mime_type":"image/png","size_bytes":0}`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "size=0")
	// 权限：无内容权限的员工与顾客不能申请上传地址
	w = f.do(t, "POST", "/v1/merchant/media/upload-url", f.tokens["staff"], upBody, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "员工无内容权限申请上传")
	w = f.do(t, "POST", "/v1/merchant/media/upload-url", f.tokens["customer"], upBody, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "顾客申请商户上传")

	// 直传：篡改签名 403；Content-Type 不一致 400；合法直传 204
	u, err := url.Parse(up.UploadURL)
	if err != nil {
		t.Fatalf("解析上传地址失败: %v", err)
	}
	validURI := u.RequestURI()
	bad := *u
	q := bad.Query()
	q.Set("sig", "0000")
	bad.RawQuery = q.Encode()
	w = f.do(t, "PUT", bad.RequestURI(), "", string(payload), map[string]string{"Content-Type": "image/png"})
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "篡改签名直传")
	w = f.do(t, "PUT", validURI, "", string(payload), map[string]string{"Content-Type": "image/jpeg"})
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "Content-Type 不一致")
	w = f.do(t, "PUT", validURI, "", string(payload), map[string]string{"Content-Type": "image/png"})
	t09ExpectOK(t, w, http.StatusNoContent, "合法直传")

	// complete：声明 sha256 不一致 → 422 且拒绝
	w = f.do(t, "POST", "/v1/merchant/media/"+mediaID+"/complete", owner, `{"sha256":"`+strings.Repeat("0", 64)+`"}`, nil)
	t09ExpectErr(t, w, http.StatusUnprocessableEntity, "RULE_VIOLATION", "sha256 不一致")
	t09Equal(t, "校验失败后 media 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM media_asset WHERE id = ?", mediaID), "rejected")
	w = f.do(t, "POST", "/v1/merchant/media/"+mediaID+"/complete", owner, `{"sha256":"`+hash+`"}`, nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "拒绝后不可再完成")

	// 第二个媒体：合法上传并 complete（校验 sha256/mime/size）
	payload2 := append([]byte("\x89PNG\r\n\x1a\n"), []byte("TEST_T11_PNG_SECOND_PAYLOAD")...)
	sum2 := sha256.Sum256(payload2)
	hash2 := hex.EncodeToString(sum2[:])
	w = f.do(t, "POST", "/v1/merchant/media/upload-url", owner, fmt.Sprintf(`{"filename":"TEST_second.png","media_type":"image","mime_type":"image/png","size_bytes":%d}`, len(payload2)), nil)
	t09ExpectOK(t, w, http.StatusOK, "申请第二媒体上传地址")
	up2 := t09Decode[t11UploadResp](t, w, "申请第二媒体上传地址")
	u2, _ := url.Parse(up2.UploadURL)
	w = f.do(t, "PUT", u2.RequestURI(), "", string(payload2), map[string]string{"Content-Type": "image/png"})
	t09ExpectOK(t, w, http.StatusNoContent, "第二媒体直传")
	w = f.do(t, "POST", "/v1/merchant/media/"+up2.MediaID+"/complete", owner, `{"sha256":"`+hash2+`"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "第二媒体 complete")
	m2 := t09Decode[t11MediaResp](t, w, "第二媒体 complete")
	t09Equal(t, "media2 id", m2.ID, up2.MediaID)
	t09Equal(t, "media2 status", m2.Status, "ready")
	t09Equal(t, "media2 mime", t10DerefStr(m2.MimeType), "image/png")
	t09Equal(t, "media2 size", t10DerefInt(m2.SizeBytes), len(payload2))
	t09Equal(t, "media2 url", m2.URL, t11PublicBase+"/media/"+t09QueryStr(t, gdb, "SELECT storage_key AS v FROM media_asset WHERE id = ?", up2.MediaID))
	t09Equal(t, "DB media2 status", t09QueryStr(t, gdb, "SELECT status AS v FROM media_asset WHERE id = ?", up2.MediaID), "ready")
	t09Equal(t, "DB media2 sha256", t09QueryStr(t, gdb, "SELECT sha256 AS v FROM media_asset WHERE id = ?", up2.MediaID), hash2)
	t09Equal(t, "DB media2 mime", t09QueryStr(t, gdb, "SELECT mime AS v FROM media_asset WHERE id = ?", up2.MediaID), "image/png")
	t09Equal(t, "DB media2 size", t09QueryInt(t, gdb, "SELECT size_bytes AS v FROM media_asset WHERE id = ?", up2.MediaID), len(payload2))
	info, err := e.local.Stat(context.Background(), t09QueryStr(t, gdb, "SELECT storage_key AS v FROM media_asset WHERE id = ?", up2.MediaID))
	if err != nil {
		t.Fatalf("本地对象不存在: %v", err)
	}
	if info.SHA256 != hash2 || info.MimeType != "image/png" || info.Size != int64(len(payload2)) {
		t.Errorf("本地对象校验信息异常: %+v", info)
	}
	// complete 幂等
	w = f.do(t, "POST", "/v1/merchant/media/"+up2.MediaID+"/complete", owner, `{"sha256":"`+hash2+`"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "complete 幂等重放")
	t09Equal(t, "幂等重放不新增成功审计", f.countAudit(t, "media.complete", ""), int64(2))
	// 公开访问地址可读取（仅校验通过的 ready 对象可读）
	pubURL, _ := url.Parse(m2.URL)
	w = f.do(t, "GET", pubURL.Path, "", "", nil)
	t09ExpectOK(t, w, http.StatusOK, "读取媒体公开地址")
	if w.Body.String() != string(payload2) {
		t.Errorf("读取媒体内容不一致")
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "image/png") {
		t.Errorf("媒体响应 Content-Type=%q", ct)
	}
	// 未上传对象 complete → 422 且标记 rejected
	w = f.do(t, "POST", "/v1/merchant/media/upload-url", owner, fmt.Sprintf(`{"filename":"missing.png","media_type":"image","mime_type":"image/png","size_bytes":%d}`, len(payload)), nil)
	t09ExpectOK(t, w, http.StatusOK, "申请第三媒体上传地址")
	up3 := t09Decode[t11UploadResp](t, w, "申请第三媒体上传地址")
	w = f.do(t, "POST", "/v1/merchant/media/"+up3.MediaID+"/complete", owner, "", nil)
	t09ExpectErr(t, w, http.StatusUnprocessableEntity, "RULE_VIOLATION", "对象缺失 complete")
	t09Equal(t, "对象缺失后状态", t09QueryStr(t, gdb, "SELECT status AS v FROM media_asset WHERE id = ?", up3.MediaID), "rejected")
	// 非本商户/不存在媒体 complete → 404
	w = f.do(t, "POST", "/v1/merchant/media/TEST_NOT_EXISTS_MEDIA/complete", owner, "", nil)
	t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "不存在媒体 complete")

	// ---- 内容：草稿、content.publish 开关、自动审核、公开列表、互动 ----
	w = f.do(t, "POST", "/v1/content", f.tokens["customer"], `{"type":"note","title":"TEST_顾客发布","body":"x"}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "顾客创建内容")

	w = f.do(t, "POST", "/v1/merchant/contents", owner, `{"type":"note","title":"TEST_草稿内容","body":"TEST_草稿正文","draft":true}`, nil)
	t09ExpectOK(t, w, http.StatusCreated, "创建草稿内容")
	draft := t09Decode[t11ContentResp](t, w, "创建草稿内容")
	if len(draft.ID) != 26 || draft.ReviewStatus != "pending" || draft.PublishedAt != nil {
		t.Fatalf("草稿响应异常: %+v", draft)
	}
	draftID := draft.ID
	t09Equal(t, "DB 草稿状态", t09QueryStr(t, gdb, "SELECT review_status AS v FROM content_post WHERE id = ?", draftID), "draft")
	t09Equal(t, "DB 草稿 published_at 为空", t09QueryNullStr(t, gdb, "SELECT published_at AS v FROM content_post WHERE id = ?", draftID) == nil, true)

	// 关闭 content.publish：发布被阻止，草稿保存仍允许
	w = f.t05PutFlag(t, "global", "", featureflag.ContentPublish, false, "TEST_关闭内容发布")
	t09ExpectOK(t, w, http.StatusOK, "关闭 content.publish")
	w = f.do(t, "PATCH", "/v1/content/"+draftID, owner, `{"draft":false}`, nil)
	msg, det := t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "content.publish 关闭时发布草稿")
	if det["feature_key"] != featureflag.ContentPublish {
		t.Errorf("FEATURE_DISABLED details.feature_key=%v want=%s (%s)", det["feature_key"], featureflag.ContentPublish, msg)
	}
	w = f.do(t, "POST", "/v1/merchant/contents", owner, `{"type":"note","title":"TEST_关闭期间草稿","draft":true}`, nil)
	t09ExpectOK(t, w, http.StatusCreated, "关闭 content.publish 时仍可保存草稿")
	w = f.do(t, "POST", "/v1/merchant/contents", owner, `{"type":"note","title":"TEST_关闭期间发布"}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "content.publish 关闭时直接发布")
	t09Equal(t, "DB 草稿仍为 draft", t09QueryStr(t, gdb, "SELECT review_status AS v FROM content_post WHERE id = ?", draftID), "draft")
	w = f.t05PutFlag(t, "global", "", featureflag.ContentPublish, true, "TEST_恢复内容发布")
	t09ExpectOK(t, w, http.StatusOK, "恢复 content.publish")

	// 恢复后发布草稿（moderation.auto_approve 默认 true → approved）
	w = f.do(t, "PATCH", "/v1/merchant/contents/"+draftID, owner, `{"draft":false}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "发布草稿")
	pub := t09Decode[t11ContentResp](t, w, "发布草稿")
	t09Equal(t, "发布后 review_status", pub.ReviewStatus, "approved")
	if pub.PublishedAt == nil {
		t.Errorf("发布后 published_at 为空")
	}
	t09Equal(t, "DB 发布状态", t09QueryStr(t, gdb, "SELECT review_status AS v FROM content_post WHERE id = ?", draftID), "approved")

	// 公开列表可见
	w = f.do(t, "GET", "/v1/content?merchant_id="+f.merchantID, "", "", nil)
	t09ExpectOK(t, w, http.StatusOK, "公开内容列表")
	pubList := t09Decode[t09Page[t11ContentResp]](t, w, "公开内容列表")
	if t11FindContent(t, pubList.Items, draftID) == nil {
		t.Errorf("已发布内容未出现在公开列表: %+v", pubList.Items)
	}
	w = f.do(t, "GET", "/v1/merchants/"+f.merchantID+"/contents", "", "", nil)
	t09ExpectOK(t, w, http.StatusOK, "商户公开内容列表")
	mPub := t09Decode[t09Page[t11ContentResp]](t, w, "商户公开内容列表")
	if t11FindContent(t, mPub.Items, draftID) == nil {
		t.Errorf("已发布内容未出现在商户公开列表")
	}

	// 创建带媒体与标签的已发布内容
	mediaURL := m2.URL
	w = f.do(t, "POST", "/v1/merchant/contents", owner, t11JSON(map[string]any{
		"type": "dish_story", "title": "TEST_成品动态", "body": "TEST_今日备菜", "media_urls": []string{mediaURL}, "tags": []string{"TEST_标签"},
	}), nil)
	t09ExpectOK(t, w, http.StatusCreated, "创建已发布内容")
	c2 := t09Decode[t11ContentResp](t, w, "创建已发布内容")
	t09Equal(t, "已发布内容状态", c2.ReviewStatus, "approved")
	if c2.MediaURLs == nil || len(*c2.MediaURLs) != 1 || (*c2.MediaURLs)[0] != mediaURL {
		t.Errorf("内容 media_urls 异常: %+v", c2.MediaURLs)
	}
	if c2.Tags == nil || len(*c2.Tags) != 1 || (*c2.Tags)[0] != "TEST_标签" {
		t.Errorf("内容 tags 异常: %+v", c2.Tags)
	}
	// 参数校验
	w = f.do(t, "POST", "/v1/merchant/contents", owner, `{"type":"bad","title":"TEST_x"}`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "非法内容类型")
	w = f.do(t, "POST", "/v1/merchant/contents", owner, `{"type":"note","title":""}`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "空标题")

	// 内容反应：幂等点赞 / 有用 / 取消
	w = f.do(t, "POST", "/v1/content/"+draftID+"/reactions", f.tokens["customer"], `{"type":"like"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "内容点赞")
	r1 := t09Decode[t11ReactionResp](t, w, "内容点赞")
	t09Equal(t, "点赞计数", r1.Count, 1)
	t09Equal(t, "点赞 reacted", r1.Reacted, true)
	w = f.do(t, "POST", "/v1/content/"+draftID+"/reactions", f.tokens["customer"], `{"type":"like"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "重复点赞幂等")
	r1b := t09Decode[t11ReactionResp](t, w, "重复点赞幂等")
	t09Equal(t, "重复点赞计数不变", r1b.Count, 1)
	t09Equal(t, "DB reaction 数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM reaction WHERE target_type = 'content_post' AND target_id = ? AND type = 'like'", draftID), 1)
	w = f.do(t, "POST", "/v1/content/"+draftID+"/reactions", f.tokens["customer2"], `{"type":"useful"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "内容有用反应")
	r2 := t09Decode[t11ReactionResp](t, w, "内容有用反应")
	t09Equal(t, "useful 类型", r2.Type, "useful")
	t09Equal(t, "useful 计数", r2.Count, 1)
	w = f.do(t, "POST", "/v1/content/"+draftID+"/reactions", f.tokens["customer"], `{"type":"bogus"}`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "非法反应类型")
	w = f.do(t, "DELETE", "/v1/content/"+draftID+"/reactions", f.tokens["customer"], "", nil)
	t09ExpectOK(t, w, http.StatusNoContent, "取消内容反应")
	t09Equal(t, "取消后 like_count", t09QueryInt(t, gdb, "SELECT like_count AS v FROM content_post WHERE id = ?", draftID), 0)
	w = f.do(t, "DELETE", "/v1/content/"+draftID+"/reactions", f.tokens["customer"], "", nil)
	t09ExpectOK(t, w, http.StatusNoContent, "重复取消幂等")
	t09Equal(t, "DB like reaction 已删", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM reaction WHERE target_type = 'content_post' AND target_id = ? AND user_id = ?", draftID, f.custID), 0)

	// 关闭 moderation.auto_approve：新内容进入 pending，公众不可见；管理员审核后可见
	w = f.t05PutFlag(t, "global", "", featureflag.ModerationAutoApprove, false, "TEST_关闭自动通过")
	t09ExpectOK(t, w, http.StatusOK, "关闭 moderation.auto_approve")
	w = f.do(t, "POST", "/v1/merchant/contents", owner, `{"type":"announcement","title":"TEST_待审核内容"}`, nil)
	t09ExpectOK(t, w, http.StatusCreated, "创建待审核内容")
	pending := t09Decode[t11ContentResp](t, w, "创建待审核内容")
	t09Equal(t, "待审核内容 review_status", pending.ReviewStatus, "pending")
	if pending.PublishedAt != nil {
		t.Errorf("待审核内容 published_at 应为空")
	}
	t09Equal(t, "DB pending 状态", t09QueryStr(t, gdb, "SELECT review_status AS v FROM content_post WHERE id = ?", pending.ID), "pending")
	w = f.do(t, "GET", "/v1/content?merchant_id="+f.merchantID, "", "", nil)
	t09ExpectOK(t, w, http.StatusOK, "公开列表（待审核不可见）")
	pList := t09Decode[t09Page[t11ContentResp]](t, w, "公开列表（待审核不可见）")
	if t11FindContent(t, pList.Items, pending.ID) != nil {
		t.Errorf("待审核内容不应出现在公开列表")
	}
	w = f.do(t, "GET", "/v1/admin/contents?review_status=pending", f.tokens["admin"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "管理端内容审核列表")
	aList := t09Decode[t09Page[t11ContentResp]](t, w, "管理端内容审核列表")
	if t11FindContent(t, aList.Items, pending.ID) == nil {
		t.Errorf("待审核内容未出现在管理端列表")
	}
	w = f.do(t, "POST", "/v1/admin/contents/"+pending.ID+"/review", f.tokens["admin"], `{"resolution":"approve","note":"TEST_审核通过"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "管理员审核通过内容")
	ap := t09Decode[t11ContentResp](t, w, "管理员审核通过内容")
	t09Equal(t, "审核通过后状态", ap.ReviewStatus, "approved")
	if ap.PublishedAt == nil {
		t.Errorf("审核通过后 published_at 为空")
	}
	t09Equal(t, "DB approved", t09QueryStr(t, gdb, "SELECT review_status AS v FROM content_post WHERE id = ?", pending.ID), "approved")
	t09Equal(t, "内容审核工单 target_type", t09QueryStr(t, gdb, "SELECT target_type AS v FROM moderation_case WHERE target_id = ? ORDER BY created_at ASC LIMIT 1", pending.ID), "content_post")
	t09Equal(t, "内容审核工单 source", t09QueryStr(t, gdb, "SELECT source AS v FROM moderation_case WHERE target_id = ? ORDER BY created_at ASC LIMIT 1", pending.ID), "moderation")
	w = f.do(t, "GET", "/v1/content?merchant_id="+f.merchantID, "", "", nil)
	t09ExpectOK(t, w, http.StatusOK, "公开列表（审核通过后可见）")
	pList2 := t09Decode[t09Page[t11ContentResp]](t, w, "公开列表（审核通过后可见）")
	if t11FindContent(t, pList2.Items, pending.ID) == nil {
		t.Errorf("审核通过后内容应出现在公开列表")
	}
	w = f.do(t, "POST", "/v1/admin/contents/"+pending.ID+"/review", f.tokens["customer"], `{"resolution":"hide"}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "顾客审核内容")
	w = f.do(t, "POST", "/v1/admin/contents/"+pending.ID+"/review", f.tokens["admin"], `{"resolution":"hide","note":"TEST_下架"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "管理员下架内容")
	hp := t09Decode[t11ContentResp](t, w, "管理员下架内容")
	t09Equal(t, "下架后 DTO 状态", hp.ReviewStatus, "rejected")
	t09Equal(t, "DB hidden", t09QueryStr(t, gdb, "SELECT review_status AS v FROM content_post WHERE id = ?", pending.ID), "hidden")
	w = f.do(t, "GET", "/v1/content?merchant_id="+f.merchantID, "", "", nil)
	t09ExpectOK(t, w, http.StatusOK, "公开列表（下架后不可见）")
	pList3 := t09Decode[t09Page[t11ContentResp]](t, w, "公开列表（下架后不可见）")
	if t11FindContent(t, pList3.Items, pending.ID) != nil {
		t.Errorf("下架内容不应出现在公开列表")
	}
	t09Equal(t, "content.review 审计数", f.countAudit(t, "content.review", ""), int64(2))
	w = f.t05PutFlag(t, "global", "", featureflag.ModerationAutoApprove, true, "TEST_恢复自动通过")
	t09ExpectOK(t, w, http.StatusOK, "恢复 moderation.auto_approve")

	// 商户内容列表与编辑、软删除
	w = f.do(t, "GET", "/v1/merchant/contents", owner, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "商户内容列表")
	mList := t09Decode[t09Page[t11ContentResp]](t, w, "商户内容列表")
	if t11FindContent(t, mList.Items, c2.ID) == nil {
		t.Errorf("商户内容列表缺少已发布内容")
	}
	w = f.do(t, "GET", "/v1/merchant/contents", f.tokens["customer"], "", nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "顾客访问商户内容列表")
	w = f.do(t, "PATCH", "/v1/content/"+c2.ID, owner, `{"title":"TEST_新标题"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "更新内容标题")
	upd := t09Decode[t11ContentResp](t, w, "更新内容标题")
	t09Equal(t, "更新后标题", upd.Title, "TEST_新标题")
	t09Equal(t, "DB 标题", t09QueryStr(t, gdb, "SELECT title AS v FROM content_post WHERE id = ?", c2.ID), "TEST_新标题")
	w = f.do(t, "DELETE", "/v1/merchant/contents/"+c2.ID, owner, "", nil)
	t09ExpectOK(t, w, http.StatusNoContent, "删除内容")
	t09Equal(t, "删除后 deleted_at 非空", t09QueryNullStr(t, gdb, "SELECT deleted_at AS v FROM content_post WHERE id = ?", c2.ID) == nil, false)
	w = f.do(t, "DELETE", "/v1/merchant/contents/"+c2.ID, owner, "", nil)
	t09ExpectOK(t, w, http.StatusNoContent, "重复删除幂等")
	w = f.do(t, "GET", "/v1/content?merchant_id="+f.merchantID, "", "", nil)
	t09ExpectOK(t, w, http.StatusOK, "公开列表（删除后）")
	pList4 := t09Decode[t09Page[t11ContentResp]](t, w, "公开列表（删除后）")
	if t11FindContent(t, pList4.Items, c2.ID) != nil {
		t.Errorf("已删除内容不应出现在公开列表")
	}
	t09Equal(t, "content.create 审计数", f.countAudit(t, "content.create", ""), int64(4))
}

// TestT11ReviewModerationAppealFlow 覆盖评价资格/唯一/低分不隐藏、商户回复、举报→审核→申诉全链路与审计。
func TestT11ReviewModerationAppealFlow(t *testing.T) {
	e := t11Setup(t)
	f := e.f
	gdb := e.gdb
	owner := f.tokens["owner"]
	admin := f.tokens["admin"]
	cust := f.tokens["customer"]
	cust2 := f.tokens["customer2"]

	// 未核销订单（已支付未确认/核销）
	pub := e.newSession(t, 3800, 5, 3)
	unpaidResp := e.createAndPay(t, pub, 1, "TEST_T11_BK_UNREDEEMED")
	unredeemedID := unpaidResp.Booking.ID
	redeemedID, _ := e.redeemedBooking(t, "TEST_T11_BK_REDEEMED")

	// 非本人订单不可评价
	w := f.do(t, "POST", "/v1/bookings/"+redeemedID+"/review", cust2, `{"rating":5,"content":"TEST_非本人评价"}`, nil)
	t09ExpectErr(t, w, http.StatusUnprocessableEntity, "RULE_VIOLATION", "非本人订单评价")
	// 未核销订单不可评价
	w = f.do(t, "POST", "/v1/bookings/"+unredeemedID+"/review", cust, `{"rating":5,"content":"TEST_未核销评价"}`, nil)
	t09ExpectErr(t, w, http.StatusUnprocessableEntity, "RULE_VIOLATION", "未核销订单评价")
	// 不存在订单 404
	w = f.do(t, "POST", "/v1/bookings/TEST_NOT_EXISTS_BOOKING/review", cust, `{"rating":5}`, nil)
	t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "不存在订单评价")
	// 非法评分
	w = f.do(t, "POST", "/v1/bookings/"+redeemedID+"/review", cust, `{"rating":0}`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "评分 0")
	w = f.do(t, "POST", "/v1/bookings/"+redeemedID+"/review", cust, `{"rating":6}`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "评分 6")

	// 1 星评价：必须保持 published（不因低分自动隐藏）
	w = f.do(t, "POST", "/v1/bookings/"+redeemedID+"/review", cust, `{"rating":1,"content":"TEST_低分评价","images":["https://img.test/1.png"]}`, nil)
	t09ExpectOK(t, w, http.StatusCreated, "提交 1 星评价")
	rev := t09Decode[t11ReviewResp](t, w, "提交 1 星评价")
	if len(rev.ID) != 26 || rev.BookingID != redeemedID || rev.MerchantID != f.merchantID || rev.UserID != f.custID || rev.Rating != 1 {
		t.Fatalf("评价响应异常: %+v", rev)
	}
	t09Equal(t, "评价 DTO 状态", rev.Status, "approved")
	t09Equal(t, "DB 1 星评价状态", t09QueryStr(t, gdb, "SELECT status AS v FROM review WHERE id = ?", rev.ID), "published")
	t09Equal(t, "DB 评分", t09QueryInt(t, gdb, "SELECT rating AS v FROM review WHERE id = ?", rev.ID), 1)
	t09Equal(t, "DB 评价内容", t09QueryStr(t, gdb, "SELECT body AS v FROM review WHERE id = ?", rev.ID), "TEST_低分评价")
	reviewID := rev.ID
	t09Equal(t, "review.create 审计数", f.countAudit(t, "review.create", ""), int64(1))
	t09Equal(t, "event_log review_created 数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM event_log WHERE event_type = 'review_created' AND dedup_key = ?", "review_created:"+reviewID), 1)

	// 重复评价 409 DUPLICATE_REVIEW
	w = f.do(t, "POST", "/v1/bookings/"+redeemedID+"/review", cust, `{"rating":5,"content":"TEST_重复评价"}`, nil)
	t09ExpectErr(t, w, http.StatusConflict, "DUPLICATE_REVIEW", "重复评价")
	t09Equal(t, "DB 评价数唯一", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM review WHERE booking_id = ?", redeemedID), 1)
	t09Equal(t, "重复评价不新增审计", f.countAudit(t, "review.create", ""), int64(1))

	// 商户评价列表与回复
	w = f.do(t, "GET", "/v1/merchant/reviews", owner, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "商户评价列表")
	mr := t09Decode[t09Page[t11ReviewResp]](t, w, "商户评价列表")
	if mr.Total != 1 || len(mr.Items) != 1 || mr.Items[0].ID != reviewID {
		t.Fatalf("商户评价列表异常: %+v", mr)
	}
	w = f.do(t, "GET", "/v1/merchant/reviews", f.tokens["staff"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "员工查看评价列表")
	w = f.do(t, "GET", "/v1/merchant/reviews", cust, "", nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "顾客访问商户评价列表")

	w = f.do(t, "POST", "/v1/merchant/reviews/"+reviewID+"/reply", f.tokens["staff"], `{"content":"TEST_员工回复"}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "无内容权限员工回复评价")
	w = f.do(t, "POST", "/v1/merchant/reviews/"+reviewID+"/reply", owner, `{"content":"  "}`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "空回复")
	w = f.do(t, "POST", "/v1/merchant/reviews/"+reviewID+"/reply", owner, `{"content":"TEST_商户回复"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "商户回复评价")
	rep := t09Decode[t11ReviewResp](t, w, "商户回复评价")
	t09Equal(t, "回复内容", t10DerefStr(rep.Reply), "TEST_商户回复")
	if rep.RepliedAt == nil {
		t.Errorf("回复时间 replied_at 为空")
	}
	t09Equal(t, "DB 回复", t09QueryStr(t, gdb, "SELECT reply_body AS v FROM review WHERE id = ?", reviewID), "TEST_商户回复")
	t09Equal(t, "DB 回复人", t09QueryStr(t, gdb, "SELECT replied_by AS v FROM review WHERE id = ?", reviewID), f.ownerID)
	t09Equal(t, "review.reply 审计数", f.countAudit(t, "review.reply", ""), int64(1))

	// 评价反应：幂等与类型区分
	w = f.do(t, "POST", "/v1/reviews/"+reviewID+"/reactions", cust2, `{"type":"useful"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "评价有用反应")
	rr := t09Decode[t11ReactionResp](t, w, "评价有用反应")
	t09Equal(t, "评价反应计数", rr.Count, 1)
	t09Equal(t, "评价反应类型", rr.Type, "useful")
	w = f.do(t, "POST", "/v1/reviews/"+reviewID+"/reactions", cust2, `{"type":"useful"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "评价反应幂等")
	rr2 := t09Decode[t11ReactionResp](t, w, "评价反应幂等")
	t09Equal(t, "重复评价反应计数不变", rr2.Count, 1)
	w = f.do(t, "POST", "/v1/reviews/"+reviewID+"/reactions", cust, `{"type":"like"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "评价点赞")
	rr3 := t09Decode[t11ReactionResp](t, w, "评价点赞")
	t09Equal(t, "评价点赞计数", rr3.Count, 1)
	t09Equal(t, "DB 评价反应行数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM reaction WHERE target_type = 'review' AND target_id = ?", reviewID), 2)
	w = f.do(t, "POST", "/v1/reviews/"+reviewID+"/reactions", cust2, `{"type":"dislike"}`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "非法评价反应类型")

	// 举报校验
	w = f.do(t, "POST", "/v1/moderation/reports", cust2, `{"target_type":"review","target_id":"TEST_NOT_EXISTS_REVIEW","reason":"TEST_举报"}`, nil)
	t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "举报不存在评价")
	w = f.do(t, "POST", "/v1/moderation/reports", cust2, `{"target_type":"booking","target_id":reviewID,"reason":"TEST_举报"}`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "非法举报对象类型")
	w = f.do(t, "POST", "/v1/moderation/reports", cust2, `{"target_type":"review","target_id":"`+reviewID+`","reason":"  "}`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "空举报原因")

	// 顾客举报评价 → 生成 open 工单
	w = f.do(t, "POST", "/v1/moderation/reports", cust2, `{"target_type":"review","target_id":"`+reviewID+`","reason":"TEST_虚假评价","detail":"TEST_补充说明","evidence_urls":["https://ev.test/1"]}`, nil)
	t09ExpectOK(t, w, http.StatusCreated, "举报评价")
	mc := t09Decode[t11ModerationResp](t, w, "举报评价")
	if len(mc.ID) != 26 || mc.TargetType != "review" || mc.TargetID != reviewID || mc.Status != "open" || mc.Resolution != nil {
		t.Fatalf("举报工单响应异常: %+v", mc)
	}
	if t10DerefStr(mc.ReporterID) != e.cust2 || !strings.Contains(t10DerefStr(mc.Reason), "TEST_虚假评价") || !strings.Contains(t10DerefStr(mc.Reason), "TEST_补充说明") {
		t.Errorf("举报工单字段异常: %+v", mc)
	}
	caseID := mc.ID
	t09Equal(t, "DB 工单状态", t09QueryStr(t, gdb, "SELECT status AS v FROM moderation_case WHERE id = ?", caseID), "open")
	t09Equal(t, "DB 工单 source", t09QueryStr(t, gdb, "SELECT source AS v FROM moderation_case WHERE id = ?", caseID), "user_report")
	t09Equal(t, "DB 工单 merchant", t09QueryStr(t, gdb, "SELECT merchant_id AS v FROM moderation_case WHERE id = ?", caseID), f.merchantID)
	rawEv := t09QueryStr(t, gdb, "SELECT CAST(evidence_urls_json AS CHAR) AS v FROM moderation_case WHERE id = ?", caseID)
	t10RequireContains(t, "举报证据 JSON", rawEv, "https://ev.test/1")
	t09Equal(t, "moderation.case.create 审计数", f.countAudit(t, "moderation.case.create", ""), int64(1))

	w = f.do(t, "GET", "/v1/moderation/mine", cust2, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "我的举报列表")
	mine := t09Decode[t09Page[t11ModerationResp]](t, w, "我的举报列表")
	if mine.Total != 1 || mine.Items[0].ID != caseID {
		t.Errorf("我的举报列表异常: %+v", mine)
	}
	w = f.do(t, "GET", "/v1/moderation/mine", cust, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "无举报用户列表")
	mineOther := t09Decode[t09Page[t11ModerationResp]](t, w, "无举报用户列表")
	t09Equal(t, "其他用户看不到举报", mineOther.Total, 0)

	// 管理端工单列表与权限
	w = f.do(t, "GET", "/v1/admin/moderation-cases?status=open&target_type=review", admin, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "管理员工单列表")
	ac := t09Decode[t09Page[t11ModerationResp]](t, w, "管理员工单列表")
	if ac.Total != 1 || ac.Items[0].ID != caseID {
		t.Errorf("管理员工单列表异常: %+v", ac)
	}
	w = f.do(t, "GET", "/v1/admin/moderation-cases", cust, "", nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "顾客访问工单列表")
	w = f.do(t, "GET", "/v1/admin/moderation-cases?status=bogus", admin, "", nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "非法工单状态过滤")
	w = f.do(t, "GET", "/v1/admin/moderation-cases?target_type=booking", admin, "", nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "非法工单对象过滤")

	// 平台处理 uphold：评价隐藏 + 工单留痕
	w = f.do(t, "POST", "/v1/admin/moderation-cases/"+caseID+"/resolve", cust, `{"resolution":"uphold"}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "顾客处理工单")
	w = f.do(t, "POST", "/v1/admin/moderation-cases/"+caseID+"/resolve", admin, `{"resolution":"bogus"}`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "非法处理结论")
	w = f.do(t, "POST", "/v1/admin/moderation-cases/"+caseID+"/resolve", admin, `{"resolution":"uphold","note":"TEST_维持举报"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "管理员 uphold 工单")
	rc := t09Decode[t11ModerationResp](t, w, "管理员 uphold 工单")
	t09Equal(t, "工单处理状态 DTO", rc.Status, "resolved")
	t09Equal(t, "工单处理结论 DTO", t10DerefStr(rc.Resolution), "uphold")
	t09Equal(t, "工单处理说明", t10DerefStr(rc.ResolutionNote), "TEST_维持举报")
	t09Equal(t, "工单处理人", t10DerefStr(rc.ResolvedBy), f.adminID)
	if rc.ResolvedAt == nil {
		t.Errorf("工单 resolved_at 为空")
	}
	t09Equal(t, "DB 工单状态", t09QueryStr(t, gdb, "SELECT status AS v FROM moderation_case WHERE id = ?", caseID), "upheld")
	t09Equal(t, "DB 工单 resolution", t09QueryStr(t, gdb, "SELECT resolution AS v FROM moderation_case WHERE id = ?", caseID), "uphold")
	t09Equal(t, "DB handling_note", t09QueryStr(t, gdb, "SELECT handling_note AS v FROM moderation_case WHERE id = ?", caseID), "TEST_维持举报")
	t09Equal(t, "DB handled_by", t09QueryStr(t, gdb, "SELECT handled_by AS v FROM moderation_case WHERE id = ?", caseID), f.adminID)
	t09Equal(t, "uphold 后评价隐藏", t09QueryStr(t, gdb, "SELECT status AS v FROM review WHERE id = ?", reviewID), "hidden")
	au := f.findAudit(t, "action = ? AND target_id = ?", "moderation.case.resolve", caseID)
	auc := t05DecodeAuditAfter(t, au)
	t09Equal[any](t, "审计 handling_note", auc["handling_note"], "TEST_维持举报")
	t09Equal[any](t, "审计 handled_by", auc["handled_by"], f.adminID)
	t09Equal[any](t, "审计 target_effect", auc["target_effect"], "hide")
	t09Equal(t, "moderation.case.resolve 审计数", f.countAudit(t, "moderation.case.resolve", ""), int64(1))
	// 隐藏后的商户列表状态与互动限制
	w = f.do(t, "GET", "/v1/merchant/reviews", owner, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "隐藏后评价列表")
	mr2 := t09Decode[t09Page[t11ReviewResp]](t, w, "隐藏后评价列表")
	t09Equal(t, "隐藏后 DTO 状态", mr2.Items[0].Status, "rejected")
	w = f.do(t, "POST", "/v1/reviews/"+reviewID+"/reactions", cust2, `{"type":"like"}`, nil)
	t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "已隐藏评价不可互动")
	w = f.do(t, "POST", "/v1/admin/moderation-cases/"+caseID+"/resolve", admin, `{"resolution":"restore"}`, nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "已处理工单不可重复处理")

	// 申诉权限与校验
	w = f.do(t, "POST", "/v1/moderation/cases/"+caseID+"/appeal", owner, `{"reason":"TEST_无关申诉"}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "无关用户申诉")
	w = f.do(t, "POST", "/v1/moderation/cases/"+caseID+"/appeal", cust, `{"reason":"  "}`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "空申诉理由")
	w = f.do(t, "POST", "/v1/moderation/cases/TEST_NOT_EXISTS_CASE/appeal", cust, `{"reason":"TEST_申诉"}`, nil)
	t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "申诉不存在工单")

	// 评价作者申诉 → 新建 appeal_of 工单，原工单置 appealed
	w = f.do(t, "POST", "/v1/moderation/cases/"+caseID+"/appeal", cust, `{"reason":"TEST_申诉理由","evidence_urls":["https://ev.test/2"]}`, nil)
	t09ExpectOK(t, w, http.StatusCreated, "提交申诉")
	apc := t09Decode[t11ModerationResp](t, w, "提交申诉")
	if len(apc.ID) != 26 || apc.ID == caseID || apc.Status != "open" || apc.TargetType != "review" || apc.TargetID != reviewID || t10DerefStr(apc.ReporterID) != f.custID || t10DerefStr(apc.Reason) != "TEST_申诉理由" {
		t.Fatalf("申诉工单响应异常: %+v", apc)
	}
	appealID := apc.ID
	t09Equal(t, "DB 申诉 appeal_of", t09QueryStr(t, gdb, "SELECT appeal_of AS v FROM moderation_case WHERE id = ?", appealID), caseID)
	t09Equal(t, "DB 申诉 appellant_id", t09QueryStr(t, gdb, "SELECT appellant_id AS v FROM moderation_case WHERE id = ?", appealID), f.custID)
	t09Equal(t, "DB 申诉 source", t09QueryStr(t, gdb, "SELECT source AS v FROM moderation_case WHERE id = ?", appealID), "moderation")
	t09Equal(t, "原工单状态 appealed", t09QueryStr(t, gdb, "SELECT status AS v FROM moderation_case WHERE id = ?", caseID), "appealed")
	t09Equal(t, "moderation.case.appeal 审计数", f.countAudit(t, "moderation.case.appeal", ""), int64(1))
	t09Equal(t, "moderation.case.create 审计数（含申诉）", f.countAudit(t, "moderation.case.create", ""), int64(2))
	w = f.do(t, "POST", "/v1/moderation/cases/"+caseID+"/appeal", cust2, `{"reason":"TEST_重复申诉"}`, nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "申诉中的工单不可重复申诉")
	w = f.do(t, "POST", "/v1/moderation/cases/"+appealID+"/appeal", cust, `{"reason":"TEST_再申诉"}`, nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "申诉工单不可再申诉")

	// 平台复核申诉 restore：评价恢复 published，申诉单与原单同步落定并留痕
	w = f.do(t, "POST", "/v1/admin/moderation-cases/"+appealID+"/appeals/decide", cust, `{"resolution":"restore"}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "顾客裁决申诉")
	w = f.do(t, "POST", "/v1/admin/moderation-cases/"+appealID+"/appeals/decide", admin, `{"resolution":"bogus"}`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "非法申诉裁决")
	w = f.do(t, "POST", "/v1/admin/moderation-cases/TEST_NOT_EXISTS_CASE/appeals/decide", admin, `{"resolution":"restore"}`, nil)
	t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "裁决不存在工单")
	w = f.do(t, "POST", "/v1/admin/moderation-cases/"+appealID+"/appeals/decide", admin, `{"resolution":"restore","note":"TEST_申诉通过"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "管理员裁决申诉")
	dap := t09Decode[t11ModerationResp](t, w, "管理员裁决申诉")
	t09Equal(t, "申诉单 DTO 状态", dap.Status, "resolved")
	t09Equal(t, "申诉单 DTO 结论", t10DerefStr(dap.Resolution), "restore")
	t09Equal(t, "申诉单说明", t10DerefStr(dap.ResolutionNote), "TEST_申诉通过")
	t09Equal(t, "DB 申诉单状态", t09QueryStr(t, gdb, "SELECT status AS v FROM moderation_case WHERE id = ?", appealID), "resolved")
	t09Equal(t, "DB 申诉单结论", t09QueryStr(t, gdb, "SELECT resolution AS v FROM moderation_case WHERE id = ?", appealID), "restore")
	t09Equal(t, "DB 原单最终状态", t09QueryStr(t, gdb, "SELECT status AS v FROM moderation_case WHERE id = ?", caseID), "resolved")
	t09Equal(t, "DB 原单最终结论", t09QueryStr(t, gdb, "SELECT resolution AS v FROM moderation_case WHERE id = ?", caseID), "restore")
	t09Equal(t, "DB 原单处理说明", t09QueryStr(t, gdb, "SELECT handling_note AS v FROM moderation_case WHERE id = ?", caseID), "TEST_申诉通过")
	t09Equal(t, "DB 原单处理人", t09QueryStr(t, gdb, "SELECT handled_by AS v FROM moderation_case WHERE id = ?", caseID), f.adminID)
	t09Equal(t, "申诉通过后评价恢复", t09QueryStr(t, gdb, "SELECT status AS v FROM review WHERE id = ?", reviewID), "published")
	t09Equal(t, "moderation.case.appeal_decide 审计数", f.countAudit(t, "moderation.case.appeal_decide", ""), int64(2))
	daRow := f.findAudit(t, "action = ? AND target_id = ?", "moderation.case.appeal_decide", appealID)
	daAfter := t05DecodeAuditAfter(t, daRow)
	t09Equal[any](t, "申诉裁决审计 decision", daAfter["decision"], "restore")
	t09Equal[any](t, "申诉裁决审计 original_case_id", daAfter["original_case_id"], caseID)
	w = f.do(t, "POST", "/v1/admin/moderation-cases/"+appealID+"/appeals/decide", admin, `{"resolution":"restore"}`, nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "已裁决申诉不可重复裁决")
	w = f.do(t, "GET", "/v1/merchant/reviews", owner, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "申诉通过后评价列表")
	mr3 := t09Decode[t09Page[t11ReviewResp]](t, w, "申诉通过后评价列表")
	t09Equal(t, "申诉通过后 DTO 状态", mr3.Items[0].Status, "approved")

	// 商户举报本商户评价 → 平台 reject（恢复目标）→ 仍可继续留痕
	w = f.do(t, "POST", "/v1/merchant/reviews/"+reviewID+"/report", owner, `{"target_type":"review","target_id":"`+reviewID+`","reason":"TEST_商户举报"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "商户举报评价")
	mc2 := t09Decode[t11ModerationResp](t, w, "商户举报评价")
	t09Equal(t, "商户举报对象", mc2.TargetType, "review")
	t09Equal(t, "商户举报人", t10DerefStr(mc2.ReporterID), f.ownerID)
	w = f.do(t, "POST", "/v1/admin/moderation-cases/"+mc2.ID+"/resolve", admin, `{"resolution":"reject","note":"TEST_驳回举报"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "管理员驳回举报")
	rc2 := t09Decode[t11ModerationResp](t, w, "管理员驳回举报")
	t09Equal(t, "驳回举报 DTO 状态", rc2.Status, "resolved")
	t09Equal(t, "驳回举报 DTO 结论", t10DerefStr(rc2.Resolution), "reject")
	t09Equal(t, "DB 驳回举报状态", t09QueryStr(t, gdb, "SELECT status AS v FROM moderation_case WHERE id = ?", mc2.ID), "rejected")
	t09Equal(t, "驳回举报后评价可评", t09QueryStr(t, gdb, "SELECT status AS v FROM review WHERE id = ?", reviewID), "published")
	// 商户举报原单申诉（由原举报人 owner），平台以原单 id 裁决 uphold：维持隐藏
	w = f.do(t, "POST", "/v1/moderation/cases/"+mc2.ID+"/appeal", owner, `{"reason":"TEST_商户申诉"}`, nil)
	t09ExpectOK(t, w, http.StatusCreated, "商户举报人申诉")
	apc2 := t09Decode[t11ModerationResp](t, w, "商户举报人申诉")
	w = f.do(t, "POST", "/v1/admin/moderation-cases/"+mc2.ID+"/appeals/decide", admin, `{"decision":"uphold","comment":"TEST_维持申诉裁决"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "按原单 id 裁决申诉")
	dec2 := t09Decode[t11ModerationResp](t, w, "按原单 id 裁决申诉")
	t09Equal(t, "原单裁决响应 DTO 结论", t10DerefStr(dec2.Resolution), "uphold")
	t09Equal(t, "DB 申诉单状态 upheld", t09QueryStr(t, gdb, "SELECT status AS v FROM moderation_case WHERE id = ?", apc2.ID), "upheld")
	t09Equal(t, "DB 原单状态 resolved", t09QueryStr(t, gdb, "SELECT status AS v FROM moderation_case WHERE id = ?", mc2.ID), "resolved")
	t09Equal(t, "uphold 裁决后评价隐藏", t09QueryStr(t, gdb, "SELECT status AS v FROM review WHERE id = ?", reviewID), "hidden")
	t09Equal(t, "申诉裁决审计累计 4 条", f.countAudit(t, "moderation.case.appeal_decide", ""), int64(4))
}

// TestT11CoCreationLifecycle 覆盖共创提议全生命周期、投票唯一、评论、商户回复/采纳/试做/上架与命名同意留痕。
func TestT11CoCreationLifecycle(t *testing.T) {
	e := t11Setup(t)
	f := e.f
	gdb := e.gdb
	owner := f.tokens["owner"]
	cust := f.tokens["customer"]
	cust2 := f.tokens["customer2"]

	// 不信任客户端伪造 merchant_id：不存在商户 404
	w := f.do(t, "POST", "/v1/ideas", cust, `{"merchant_id":"TEST_FAKE_MERCHANT_ID","title":"TEST_伪造提议","description":"TEST_描述"}`, nil)
	t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "伪造 merchant_id 提交提议")
	w = f.do(t, "POST", "/v1/ideas", cust, `{"merchant_id":"","title":"TEST_提议","description":"TEST_描述"}`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "缺少 merchant_id")
	w = f.do(t, "POST", "/v1/ideas", cust, `{"merchant_id":"`+f.merchantID+`","title":"","description":"TEST_描述"}`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "缺少标题")
	w = f.do(t, "POST", "/v1/ideas", cust, `{"merchant_id":"`+f.merchantID+`","title":"TEST_提议","description":"   "}`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "缺少描述")

	// 提交提议
	w = f.do(t, "POST", "/v1/ideas", cust, `{"merchant_id":"`+f.merchantID+`","title":"TEST_创意菜","description":"TEST_创意描述"}`, nil)
	t09ExpectOK(t, w, http.StatusCreated, "提交共创提议")
	idea := t09Decode[t11IdeaResp](t, w, "提交共创提议")
	if len(idea.ID) != 26 || idea.MerchantID != f.merchantID || idea.AuthorUserID != f.custID || idea.Title != "TEST_创意菜" || idea.Status != "submitted" {
		t.Fatalf("提议响应异常: %+v", idea)
	}
	if t10DerefInt(idea.VoteCount) != 0 || t10DerefInt(idea.CommentCount) != 0 || idea.LaunchedDishID != nil || idea.ConsentRecord != nil {
		t.Errorf("提议初始字段异常: %+v", idea)
	}
	ideaID := idea.ID
	t09Equal(t, "DB 提议状态", t09QueryStr(t, gdb, "SELECT status AS v FROM co_creation_idea WHERE id = ?", ideaID), "submitted")
	t09Equal(t, "DB 提议 city 由商户推导", t09QueryStr(t, gdb, "SELECT city_id AS v FROM co_creation_idea WHERE id = ?", ideaID), f.cityID)
	progRaw := t09QueryStr(t, gdb, "SELECT CAST(progress_updates_json AS CHAR) AS v FROM co_creation_idea WHERE id = ?", ideaID)
	t10RequireContains(t, "初始进度 JSON", progRaw, "submitted")
	t09Equal(t, "idea.create 审计数", f.countAudit(t, "idea.create", ""), int64(1))
	t09Equal(t, "event_log idea_submitted 数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM event_log WHERE event_type = 'idea_submitted' AND dedup_key = ?", "idea_submitted:"+ideaID), 1)

	// 公开列表与详情（无需登录）
	w = f.do(t, "GET", "/v1/ideas?merchant_id="+f.merchantID, "", "", nil)
	t09ExpectOK(t, w, http.StatusOK, "公开提议列表")
	il := t09Decode[t09Page[t11IdeaResp]](t, w, "公开提议列表")
	if il.Total != 1 || il.Items[0].ID != ideaID {
		t.Fatalf("公开提议列表异常: %+v", il)
	}
	w = f.do(t, "GET", "/v1/ideas?merchant_id="+f.merchantID+"&status=submitted", "", "", nil)
	t09ExpectOK(t, w, http.StatusOK, "按状态筛选提议")
	ilS := t09Decode[t09Page[t11IdeaResp]](t, w, "按状态筛选提议")
	t09Equal(t, "submitted 筛选 total", ilS.Total, 1)
	w = f.do(t, "GET", "/v1/ideas?merchant_id="+f.merchantID+"&status=voting", "", "", nil)
	t09ExpectOK(t, w, http.StatusOK, "voting 状态映射筛选")
	ilV := t09Decode[t09Page[t11IdeaResp]](t, w, "voting 状态映射筛选")
	t09Equal(t, "voting 筛选 total", ilV.Total, 0)
	w = f.do(t, "GET", "/v1/ideas?status=bogus", "", "", nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "非法提议状态筛选")
	w = f.do(t, "GET", "/v1/ideas/TEST_NOT_EXISTS_IDEA", "", "", nil)
	t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "不存在提议详情")

	// 投票：同一用户幂等、不同用户累加
	w = f.do(t, "POST", "/v1/ideas/"+ideaID+"/votes", cust2, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "投票")
	v1 := t09Decode[t11IdeaResp](t, w, "投票")
	t09Equal(t, "投票后计数", t10DerefInt(v1.VoteCount), 1)
	if v1.VotedByMe == nil || !*v1.VotedByMe {
		t.Errorf("投票后 voted_by_me 应为 true")
	}
	t09Equal(t, "DB 投票数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM idea_vote WHERE idea_id = ?", ideaID), 1)
	t09Equal(t, "idea.vote 审计数", f.countAudit(t, "idea.vote", ""), int64(1))
	w = f.do(t, "POST", "/v1/ideas/"+ideaID+"/votes", cust2, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "重复投票幂等")
	v1b := t09Decode[t11IdeaResp](t, w, "重复投票幂等")
	t09Equal(t, "重复投票计数不变", t10DerefInt(v1b.VoteCount), 1)
	t09Equal(t, "DB 投票数唯一", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM idea_vote WHERE idea_id = ?", ideaID), 1)
	t09Equal(t, "重复投票不新增审计", f.countAudit(t, "idea.vote", ""), int64(1))
	w = f.do(t, "POST", "/v1/ideas/"+ideaID+"/votes", cust, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "第二用户投票")
	v2 := t09Decode[t11IdeaResp](t, w, "第二用户投票")
	t09Equal(t, "两用户投票计数", t10DerefInt(v2.VoteCount), 2)
	t09Equal(t, "DB 投票数 2", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM idea_vote WHERE idea_id = ?", ideaID), 2)
	w = f.do(t, "GET", "/v1/ideas/"+ideaID, cust, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "登录用户查看提议详情")
	det := t09Decode[t11IdeaResp](t, w, "登录用户查看提议详情")
	if det.VotedByMe == nil || !*det.VotedByMe || t10DerefInt(det.VoteCount) != 2 {
		t.Errorf("详情 voted_by_me/vote_count 异常: %+v", det)
	}
	w = f.do(t, "POST", "/v1/ideas/TEST_NOT_EXISTS_IDEA/votes", cust, "", nil)
	t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "不存在提议投票")

	// 取消投票幂等
	w = f.do(t, "DELETE", "/v1/ideas/"+ideaID+"/votes", cust2, "", nil)
	t09ExpectOK(t, w, http.StatusNoContent, "取消投票")
	t09Equal(t, "DB 投票数 1", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM idea_vote WHERE idea_id = ?", ideaID), 1)
	t09Equal(t, "vote_count 重算", t09QueryInt(t, gdb, "SELECT vote_count AS v FROM co_creation_idea WHERE id = ?", ideaID), 1)
	t09Equal(t, "idea.unvote 审计数", f.countAudit(t, "idea.unvote", ""), int64(1))
	w = f.do(t, "DELETE", "/v1/ideas/"+ideaID+"/votes", cust2, "", nil)
	t09ExpectOK(t, w, http.StatusNoContent, "重复取消投票幂等")
	t09Equal(t, "重复取消不新增审计", f.countAudit(t, "idea.unvote", ""), int64(1))

	// 评论与回复
	w = f.do(t, "POST", "/v1/ideas/"+ideaID+"/comments", cust2, `{"content":"TEST_评论一"}`, nil)
	t09ExpectOK(t, w, http.StatusCreated, "评论提议")
	cm := t09Decode[t11CommentResp](t, w, "评论提议")
	if len(cm.ID) != 26 || cm.IdeaID != ideaID || cm.UserID != e.cust2 || cm.Content != "TEST_评论一" || cm.ParentID != nil {
		t.Fatalf("评论响应异常: %+v", cm)
	}
	w = f.do(t, "POST", "/v1/ideas/"+ideaID+"/comments", cust, t11JSON(map[string]any{"content": "TEST_回复评论", "parent_id": cm.ID}), nil)
	t09ExpectOK(t, w, http.StatusCreated, "回复评论")
	cm2 := t09Decode[t11CommentResp](t, w, "回复评论")
	t09Equal(t, "回复 parent_id", t10DerefStr(cm2.ParentID), cm.ID)
	w = f.do(t, "POST", "/v1/ideas/"+ideaID+"/comments", cust, `{"content":"  "}`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "空评论")
	w = f.do(t, "POST", "/v1/ideas/"+ideaID+"/comments", cust, `{"content":"TEST_坏父评论","parent_id":"TEST_NOT_EXISTS_COMMENT"}`, nil)
	t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "父评论不存在")
	w = f.do(t, "GET", "/v1/ideas/"+ideaID, "", "", nil)
	t09ExpectOK(t, w, http.StatusOK, "评论后提议详情")
	det2 := t09Decode[t11IdeaResp](t, w, "评论后提议详情")
	t09Equal(t, "评论计数", t10DerefInt(det2.CommentCount), 2)
	t09Equal(t, "idea.comment 审计数", f.countAudit(t, "idea.comment", ""), int64(2))

	// 商户提议列表与权限
	w = f.do(t, "GET", "/v1/merchant/ideas", owner, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "商户提议列表")
	ml := t09Decode[t09Page[t11IdeaResp]](t, w, "商户提议列表")
	if ml.Total != 1 || ml.Items[0].ID != ideaID {
		t.Fatalf("商户提议列表异常: %+v", ml)
	}
	w = f.do(t, "GET", "/v1/merchant/ideas", f.tokens["staff"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "员工查看商户提议列表")
	w = f.do(t, "GET", "/v1/merchant/ideas", cust, "", nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "顾客访问商户提议列表")

	// 商户回复（仅 owner）
	w = f.do(t, "POST", "/v1/merchant/ideas/"+ideaID+"/reply", f.tokens["staff"], `{"content":"TEST_员工回复"}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "员工回复提议")
	w = f.do(t, "POST", "/v1/merchant/ideas/"+ideaID+"/reply", cust, `{"content":"TEST_顾客回复"}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "顾客回复提议")
	w = f.do(t, "POST", "/v1/merchant/ideas/"+ideaID+"/reply", owner, `{"content":"  "}`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "空商户回复")
	w = f.do(t, "POST", "/v1/merchant/ideas/"+ideaID+"/reply", owner, `{"content":"TEST_老板回复"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "商户回复提议")
	rp := t09Decode[t11IdeaResp](t, w, "商户回复提议")
	t09Equal(t, "商户回复内容", t10DerefStr(rp.MerchantReply), "TEST_老板回复")
	if rp.ReplyAt == nil {
		t.Errorf("提议 reply_at 为空")
	}
	t09Equal(t, "DB 提议回复", t09QueryStr(t, gdb, "SELECT reply_body AS v FROM co_creation_idea WHERE id = ?", ideaID), "TEST_老板回复")
	t09Equal(t, "DB 提议回复人", t09QueryStr(t, gdb, "SELECT replied_by AS v FROM co_creation_idea WHERE id = ?", ideaID), f.ownerID)
	t09Equal(t, "idea.reply 审计数", f.countAudit(t, "idea.reply", ""), int64(1))

	// 采纳 → 试做
	w = f.do(t, "POST", "/v1/merchant/ideas/"+ideaID+"/accept", owner, `{"note":"TEST_采纳说明"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "采纳提议")
	ac := t09Decode[t11IdeaResp](t, w, "采纳提议")
	t09Equal(t, "采纳后状态", ac.Status, "accepted")
	t09Equal(t, "DB accepted_at 非空", t09QueryNullStr(t, gdb, "SELECT accepted_at AS v FROM co_creation_idea WHERE id = ?", ideaID) == nil, false)
	t09Equal(t, "idea.accepted 审计数", f.countAudit(t, "idea.accepted", ""), int64(1))
	w = f.do(t, "POST", "/v1/merchant/ideas/"+ideaID+"/trial", owner, `{"note":"TEST_试做中"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "标记试做")
	tr := t09Decode[t11IdeaResp](t, w, "标记试做")
	t09Equal(t, "试做后状态", tr.Status, "trial")
	t09Equal(t, "DB trial_note", t09QueryStr(t, gdb, "SELECT trial_note AS v FROM co_creation_idea WHERE id = ?", ideaID), "TEST_试做中")
	t09Equal(t, "idea.trial 审计数", f.countAudit(t, "idea.trial", ""), int64(1))

	// 上架：必须关联菜品并记录命名同意
	dish := t09CreateDishHTTP(t, f, owner, "TEST_创意菜成品", 2800)
	w = f.do(t, "POST", "/v1/merchant/ideas/"+ideaID+"/launch", owner, t11JSON(map[string]any{"dish_id": dish.ID, "consent_record": "   "}), nil)
	t09ExpectErr(t, w, http.StatusUnprocessableEntity, "RULE_VIOLATION", "缺少命名同意记录")
	w = f.do(t, "POST", "/v1/merchant/ideas/"+ideaID+"/launch", owner, t11JSON(map[string]any{"dish_id": "", "consent_record": "TEST_顾客同意命名"}), nil)
	t09ExpectErr(t, w, http.StatusUnprocessableEntity, "RULE_VIOLATION", "缺少关联菜品")
	t09Equal(t, "失败上架状态不变", t09QueryStr(t, gdb, "SELECT status AS v FROM co_creation_idea WHERE id = ?", ideaID), "trial")
	w = f.do(t, "POST", "/v1/merchant/ideas/"+ideaID+"/launch", owner, t11JSON(map[string]any{"dish_id": "TEST_FAKE_DISH_ID", "consent_record": "TEST_顾客同意命名"}), nil)
	t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "上架关联不存在菜品")
	w = f.do(t, "POST", "/v1/merchant/ideas/"+ideaID+"/launch", f.tokens["staff"], t11JSON(map[string]any{"dish_id": dish.ID, "consent_record": "TEST_顾客同意命名"}), nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "员工上架提议")

	w = f.do(t, "POST", "/v1/merchant/ideas/"+ideaID+"/launch", owner, t11JSON(map[string]any{
		"dish_id": dish.ID, "consent_record": "TEST_顾客同意命名", "note": "TEST_正式上架",
	}), nil)
	t09ExpectOK(t, w, http.StatusOK, "上架提议")
	ln := t09Decode[t11IdeaResp](t, w, "上架提议")
	t09Equal(t, "上架后状态", ln.Status, "launched")
	t09Equal(t, "上架菜品 ID", t10DerefStr(ln.LaunchedDishID), dish.ID)
	if ln.ConsentRecord == nil || !strings.Contains(*ln.ConsentRecord, "TEST_顾客同意命名") {
		t.Errorf("上架响应 consent_record 异常: %v", ln.ConsentRecord)
	}
	t09Equal(t, "DB 上架状态", t09QueryStr(t, gdb, "SELECT status AS v FROM co_creation_idea WHERE id = ?", ideaID), "launched")
	t09Equal(t, "DB 上架 dish_id", t09QueryStr(t, gdb, "SELECT dish_id AS v FROM co_creation_idea WHERE id = ?", ideaID), dish.ID)
	t09Equal(t, "DB naming_proposal", t09QueryStr(t, gdb, "SELECT naming_proposal AS v FROM co_creation_idea WHERE id = ?", ideaID), "TEST_创意菜")
	consentRaw := t09QueryStr(t, gdb, "SELECT CAST(naming_consent_record_json AS CHAR) AS v FROM co_creation_idea WHERE id = ?", ideaID)
	t10RequireContains(t, "命名同意记录 JSON", consentRaw, f.custID, "consent_text_version", "TEST_顾客同意命名", "TEST_创意菜", ideaID)
	progRaw2 := t09QueryStr(t, gdb, "SELECT CAST(progress_updates_json AS CHAR) AS v FROM co_creation_idea WHERE id = ?", ideaID)
	t10RequireContains(t, "全生命周期进度", progRaw2, "submitted", "accepted", "trial", "launched", "TEST_试做中")
	t09Equal(t, "idea.launch 审计数", f.countAudit(t, "idea.launch", ""), int64(1))
	t09Equal(t, "event_log idea_launched 数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM event_log WHERE event_type = 'idea_launched' AND dedup_key = ?", "idea_launched:"+ideaID), 1)
	w = f.do(t, "POST", "/v1/merchant/ideas/"+ideaID+"/launch", owner, t11JSON(map[string]any{"dish_id": dish.ID, "consent_record": "TEST_再上架"}), nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "已上架提议不可重复上架")
	w = f.do(t, "GET", "/v1/ideas?merchant_id="+f.merchantID+"&status=launched", "", "", nil)
	t09ExpectOK(t, w, http.StatusOK, "按已上架筛选提议")
	ilL := t09Decode[t09Page[t11IdeaResp]](t, w, "按已上架筛选提议")
	t09Equal(t, "launched 筛选 total", ilL.Total, 1)

	// 驳回流程与非法状态迁移
	w = f.do(t, "POST", "/v1/ideas", cust2, `{"merchant_id":"`+f.merchantID+`","title":"TEST_第二提议","description":"TEST_第二描述"}`, nil)
	t09ExpectOK(t, w, http.StatusCreated, "提交第二提议")
	idea2 := t09Decode[t11IdeaResp](t, w, "提交第二提议")
	w = f.do(t, "POST", "/v1/merchant/ideas/"+idea2.ID+"/reject", owner, `{"note":"TEST_暂不采纳"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "驳回提议")
	rj := t09Decode[t11IdeaResp](t, w, "驳回提议")
	t09Equal(t, "驳回后状态", rj.Status, "rejected")
	t09Equal(t, "idea.rejected 审计数", f.countAudit(t, "idea.rejected", ""), int64(1))
	w = f.do(t, "POST", "/v1/merchant/ideas/"+idea2.ID+"/accept", owner, "", nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "驳回后不可采纳")
	w = f.do(t, "POST", "/v1/merchant/ideas/"+idea2.ID+"/trial", owner, "", nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "驳回后不可试做")
	w = f.do(t, "POST", "/v1/merchant/ideas/"+idea2.ID+"/launch", owner, t11JSON(map[string]any{"dish_id": dish.ID, "consent_record": "TEST_同意"}), nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "驳回后不可上架")
	// 不存在/跨商户提议操作 404
	w = f.do(t, "POST", "/v1/merchant/ideas/TEST_NOT_EXISTS_IDEA/accept", owner, "", nil)
	t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "操作不存在提议")
}

// TestT11ShareAttributionAndEvents 覆盖分享卡签名/解析、分享事件归因与 dedup_key 幂等、数据最小化与内容统计。
func TestT11ShareAttributionAndEvents(t *testing.T) {
	e := t11Setup(t)
	f := e.f
	gdb := e.gdb
	owner := f.tokens["owner"]

	// 准备内容与场次
	w := f.do(t, "POST", "/v1/merchant/contents", owner, `{"type":"note","title":"TEST_分享内容","body":"TEST_分享正文"}`, nil)
	t09ExpectOK(t, w, http.StatusCreated, "创建分享用内容")
	content := t09Decode[t11ContentResp](t, w, "创建分享用内容")
	contentID := content.ID
	pub := e.newSession(t, 3800, 5, 3)

	// 校验与权限
	w = f.do(t, "POST", "/v1/merchant/share-cards", owner, t11JSON(map[string]any{"merchant_id": f.merchantID, "channel": "sms"}), nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "非法分享渠道")
	w = f.do(t, "POST", "/v1/merchant/share-cards", owner, t11JSON(map[string]any{"merchant_id": f.merchant2}), nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "为其他商户生成分享卡")
	w = f.do(t, "POST", "/v1/merchant/share-cards", owner, t11JSON(map[string]any{"merchant_id": f.merchantID, "session_id": "TEST_NOT_EXISTS_SESSION"}), nil)
	t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "分享卡关联不存在场次")
	w = f.do(t, "POST", "/v1/merchant/share-cards", owner, t11JSON(map[string]any{"merchant_id": f.merchantID, "content_id": "TEST_NOT_EXISTS_CONTENT"}), nil)
	t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "分享卡关联不存在内容")
	w = f.do(t, "POST", "/v1/merchant/share-cards", f.tokens["staff"], t11JSON(map[string]any{"merchant_id": f.merchantID}), nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "无内容权限员工生成分享卡")
	w = f.do(t, "POST", "/v1/merchant/share-cards", f.tokens["customer"], t11JSON(map[string]any{"merchant_id": f.merchantID}), nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "顾客生成分享卡")

	// 生成分享卡
	w = f.do(t, "POST", "/v1/merchant/share-cards", owner, t11JSON(map[string]any{
		"merchant_id": f.merchantID, "session_id": pub.ID, "content_id": contentID, "channel": "wechat",
	}), nil)
	t09ExpectOK(t, w, http.StatusCreated, "生成分享卡")
	card := t09Decode[t11ShareCardResp](t, w, "生成分享卡")
	if card.Token == "" || card.MerchantID != f.merchantID || t10DerefStr(card.SessionID) != pub.ID {
		t.Fatalf("分享卡响应异常: %+v", card)
	}
	t09Equal(t, "分享卡落地页", card.LandingURL, t11PublicBase+"/share/"+card.Token)
	t09Equal(t, "分享卡图片", t10DerefStr(card.ImageURL), t11PublicBase+"/share/cards/"+card.Token+".png")
	t10EqualTime(t, "分享卡过期时间", &card.ExpiresAt, t09Fixed.Add(7*24*time.Hour))
	if strings.Contains(card.Token, f.ownerID) || strings.Contains(card.Token, "openid") {
		t.Errorf("分享 token 不应包含原始用户标识: %s", card.Token)
	}
	t09Equal(t, "share_card.create 审计数", f.countAudit(t, "share_card.create", ""), int64(1))
	cardAudit := f.findAudit(t, "action = ?", "share_card.create")
	cardAfter := t05DecodeAuditAfter(t, cardAudit)
	sharerRef, _ := cardAfter["sharer_ref"].(string)
	if len(sharerRef) != 64 || sharerRef != t10HashHex("user:"+f.ownerID) {
		t.Errorf("分享卡审计 sharer_ref 异常: %q", sharerRef)
	}

	// 解析分享卡（公开）：有效期、merchant/session/content 与归因参数
	w = f.do(t, "POST", "/v1/share-cards/"+card.Token+"/resolve", "", "", nil)
	t09ExpectOK(t, w, http.StatusOK, "解析分享卡")
	res := t09Decode[t11ShareResolveResp](t, w, "解析分享卡")
	if !res.Valid || t10DerefStr(res.MerchantID) != f.merchantID || t10DerefStr(res.SessionID) != pub.ID || t10DerefStr(res.ContentID) != contentID {
		t.Fatalf("分享卡解析结果异常: %+v", res)
	}
	if res.Attribution["sharer_ref"] != t10HashHex("user:"+f.ownerID) || res.Attribution["channel"] != "wechat" || res.Attribution["channel_id"] != "wechat" || res.Attribution["source"] != "share_card" || res.Attribution["merchant_id"] != f.merchantID || res.Attribution["session_id"] != pub.ID || res.Attribution["content_id"] != contentID {
		t.Errorf("分享归因参数异常: %+v", res.Attribution)
	}
	w = f.do(t, "POST", "/v1/share-cards/not-a-valid-token/resolve", "", "", nil)
	t09ExpectOK(t, w, http.StatusOK, "解析非法分享卡")
	badRes := t09Decode[t11ShareResolveResp](t, w, "解析非法分享卡")
	t09Equal(t, "非法 token valid=false", badRes.Valid, false)
	if badRes.MerchantID != nil || badRes.Attribution != nil {
		t.Errorf("非法 token 不应返回归因: %+v", badRes)
	}

	// 分享事件 1：携带 token 的浏览，含敏感 metadata 与显式 dedup_key
	viewBody := t11JSON(map[string]any{
		"channel": "wechat", "event_type": "view", "share_card_token": card.Token,
		"visitor_id": "TEST_VISITOR_OPENID_RAW_SECRET",
		"metadata": map[string]any{
			"dedup_key": "TEST_SHARE_DEDUP_1", "openid": "TEST_OPENID_SECRET",
			"phone": "13800138000", "nested": "ok",
		},
	})
	w = f.do(t, "POST", "/v1/share-events", "", viewBody, nil)
	t09ExpectOK(t, w, http.StatusAccepted, "上报分享浏览事件")
	acc1 := t09Decode[t11AcceptedResp](t, w, "上报分享浏览事件")
	if acc1.JobID == "" || acc1.Status != "accepted" {
		t.Fatalf("分享事件响应异常: %+v", acc1)
	}
	t09Equal(t, "share_event 数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM share_event"), 1)
	t09Equal(t, "event_log 数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM event_log WHERE event_type = 'share_card_viewed'"), 1)
	t09Equal(t, "share_event.event_type", t09QueryStr(t, gdb, "SELECT event_type AS v FROM share_event WHERE dedup_key = ?", "share_event:dk:TEST_SHARE_DEDUP_1"), "share_card_view")
	t09Equal(t, "share_event.source", t09QueryStr(t, gdb, "SELECT source AS v FROM share_event WHERE dedup_key = ?", "share_event:dk:TEST_SHARE_DEDUP_1"), "share_card")
	t09Equal(t, "share_event.merchant", t09QueryStr(t, gdb, "SELECT merchant_id AS v FROM share_event WHERE dedup_key = ?", "share_event:dk:TEST_SHARE_DEDUP_1"), f.merchantID)
	t09Equal(t, "share_event.city", t09QueryStr(t, gdb, "SELECT city_id AS v FROM share_event WHERE dedup_key = ?", "share_event:dk:TEST_SHARE_DEDUP_1"), f.cityID)
	t09Equal(t, "share_event.session", t09QueryStr(t, gdb, "SELECT session_id AS v FROM share_event WHERE dedup_key = ?", "share_event:dk:TEST_SHARE_DEDUP_1"), pub.ID)
	t09Equal(t, "share_event target_type", t09QueryStr(t, gdb, "SELECT target_type AS v FROM share_event WHERE dedup_key = ?", "share_event:dk:TEST_SHARE_DEDUP_1"), "content_post")
	t09Equal(t, "share_event target_id", t09QueryStr(t, gdb, "SELECT target_id AS v FROM share_event WHERE dedup_key = ?", "share_event:dk:TEST_SHARE_DEDUP_1"), contentID)
	t09Equal(t, "share_event.user_ref 长度", t09QueryInt(t, gdb, "SELECT CHAR_LENGTH(user_ref) AS v FROM share_event WHERE dedup_key = ?", "share_event:dk:TEST_SHARE_DEDUP_1"), 64)
	if got := t09QueryStr(t, gdb, "SELECT user_ref AS v FROM share_event WHERE dedup_key = ?", "share_event:dk:TEST_SHARE_DEDUP_1"); got == "TEST_VISITOR_OPENID_RAW_SECRET" || strings.Contains(got, "TEST_VISITOR") || len(got) != 64 {
		t.Errorf("share_event.user_ref 未哈希: %q", got)
	}
	t09Equal(t, "DB 无明文访客标识", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM share_event WHERE user_ref LIKE '%TEST_VISITOR%' OR share_token LIKE '%TEST_VISITOR%'"), 0)
	t09Equal(t, "event_log 无明文访客标识", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM event_log WHERE properties_json LIKE '%TEST_VISITOR%' OR user_ref LIKE '%TEST_VISITOR%'"), 0)
	t09Equal(t, "event_log 无明文 openid", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM event_log WHERE properties_json LIKE '%TEST_OPENID_SECRET%' OR properties_json LIKE '%\"openid\"%'"), 0)
	t09Equal(t, "event_log 无明文手机号", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM event_log WHERE properties_json LIKE '%13800138000%' OR properties_json LIKE '%\"phone\"%'"), 0)
	t09Equal(t, "event_log user_ref 长度", t09QueryInt(t, gdb, "SELECT CHAR_LENGTH(user_ref) AS v FROM event_log WHERE event_type = 'share_card_viewed'"), 64)
	t09Equal(t, "event_log.source", t09QueryStr(t, gdb, "SELECT source AS v FROM event_log WHERE event_type = 'share_card_viewed'"), "share_card")
	t10RequireContains(t, "event_log 属性保留普通元数据", t09QueryStr(t, gdb, "SELECT CAST(properties_json AS CHAR) AS v FROM event_log WHERE event_type = 'share_card_viewed'"), "nested", "ok", f.merchantID)
	// 幂等重放：同 dedup_key 返回同一 job_id，不新增 share_event/event_log
	w = f.do(t, "POST", "/v1/share-events", "", viewBody, nil)
	t09ExpectOK(t, w, http.StatusAccepted, "重放分享浏览事件")
	acc1b := t09Decode[t11AcceptedResp](t, w, "重放分享浏览事件")
	t09Equal(t, "重放返回同一 job_id", acc1b.JobID, acc1.JobID)
	t09Equal(t, "重放后 share_event 数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM share_event"), 1)
	t09Equal(t, "重放后 event_log 数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM event_log WHERE event_type = 'share_card_viewed'"), 1)

	// 分享事件 2：client_event_id 去重（无 token 点击，来源 = channel）
	clickBody := t11JSON(map[string]any{
		"channel": "poster", "event_type": "click", "merchant_id": f.merchantID,
		"visitor_id": "TEST_VISITOR_2", "metadata": map[string]any{"client_event_id": "TEST_CID_1"},
	})
	w = f.do(t, "POST", "/v1/share-events", "", clickBody, nil)
	t09ExpectOK(t, w, http.StatusAccepted, "上报点击事件")
	acc2 := t09Decode[t11AcceptedResp](t, w, "上报点击事件")
	t09Equal(t, "share_event.event_type click", t09QueryStr(t, gdb, "SELECT event_type AS v FROM share_event WHERE dedup_key = ?", "share_event:cid:TEST_CID_1"), "click")
	t09Equal(t, "share_event.source poster", t09QueryStr(t, gdb, "SELECT source AS v FROM share_event WHERE dedup_key = ?", "share_event:cid:TEST_CID_1"), "poster")
	t09Equal(t, "share_event 无 target", t09QueryNullStr(t, gdb, "SELECT target_id AS v FROM share_event WHERE dedup_key = ?", "share_event:cid:TEST_CID_1") == nil, true)
	t09Equal(t, "event_log share_link_click", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM event_log WHERE event_type = 'share_link_click' AND dedup_key = ?", "share_event:cid:TEST_CID_1"), 1)
	w = f.do(t, "POST", "/v1/share-events", "", clickBody, nil)
	t09ExpectOK(t, w, http.StatusAccepted, "重放点击事件")
	acc2b := t09Decode[t11AcceptedResp](t, w, "重放点击事件")
	t09Equal(t, "点击重放 job_id", acc2b.JobID, acc2.JobID)
	t09Equal(t, "点击重放不新增", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM share_event WHERE dedup_key = ?", "share_event:cid:TEST_CID_1"), 1)
	t09Equal(t, "点击重放不新增 event_log", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM event_log WHERE dedup_key = ?", "share_event:cid:TEST_CID_1"), 1)

	// 分享事件 3：携带 token 的下单转化
	bookingBody := t11JSON(map[string]any{
		"channel": "moments", "event_type": "booking", "share_card_token": card.Token,
		"visitor_id": "TEST_VISITOR_4", "metadata": map[string]any{"client_event_id": "TEST_CID_2"},
	})
	w = f.do(t, "POST", "/v1/share-events", "", bookingBody, nil)
	t09ExpectOK(t, w, http.StatusAccepted, "上报转化事件")
	t09Equal(t, "share_event convert", t09QueryStr(t, gdb, "SELECT event_type AS v FROM share_event WHERE dedup_key = ?", "share_event:cid:TEST_CID_2"), "convert")
	t09Equal(t, "event_log share_converted", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM event_log WHERE event_type = 'share_converted' AND dedup_key = ?", "share_event:cid:TEST_CID_2"), 1)

	// 分享事件 4：无 token 落地浏览（landing），metadata 携带 content_id 参与统计
	landingBody := t11JSON(map[string]any{
		"channel": "moments", "event_type": "view", "merchant_id": f.merchantID,
		"visitor_id": "TEST_VISITOR_3", "metadata": map[string]any{"client_event_id": "TEST_CID_3", "content_id": contentID},
	})
	w = f.do(t, "POST", "/v1/share-events", "", landingBody, nil)
	t09ExpectOK(t, w, http.StatusAccepted, "上报落地浏览事件")
	t09Equal(t, "share_event landing", t09QueryStr(t, gdb, "SELECT event_type AS v FROM share_event WHERE dedup_key = ?", "share_event:cid:TEST_CID_3"), "landing")
	t09Equal(t, "share_event landing source", t09QueryStr(t, gdb, "SELECT source AS v FROM share_event WHERE dedup_key = ?", "share_event:cid:TEST_CID_3"), "moments")
	t09Equal(t, "event_log share_link_landing", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM event_log WHERE event_type = 'share_link_landing' AND dedup_key = ?", "share_event:cid:TEST_CID_3"), 1)
	w = f.do(t, "POST", "/v1/share-events", "", landingBody, nil)
	t09ExpectOK(t, w, http.StatusAccepted, "重放落地浏览事件")

	// 非法事件
	w = f.do(t, "POST", "/v1/share-events", "", t11JSON(map[string]any{"channel": "wechat", "event_type": "view", "share_card_token": "bad-token"}), nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "非法分享 token")
	w = f.do(t, "POST", "/v1/share-events", "", t11JSON(map[string]any{"channel": "wechat", "event_type": "view", "share_card_token": card.Token, "merchant_id": f.merchant2}), nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "token 与 merchant_id 不一致")
	w = f.do(t, "POST", "/v1/share-events", "", t11JSON(map[string]any{"channel": "sms", "event_type": "view", "merchant_id": f.merchantID}), nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "非法渠道上报")
	w = f.do(t, "POST", "/v1/share-events", "", t11JSON(map[string]any{"channel": "wechat", "event_type": "share", "merchant_id": f.merchantID}), nil)
	t09ExpectOK(t, w, http.StatusAccepted, "上报分享创建事件")
	w = f.do(t, "POST", "/v1/share-events", "", t11JSON(map[string]any{"channel": "wechat", "event_type": "share", "merchant_id": f.merchantID}), nil)
	t09ExpectOK(t, w, http.StatusAccepted, "重复上报分享创建事件（无 dedup 时确定性去重）")
	w = f.do(t, "POST", "/v1/share-events", "", t11JSON(map[string]any{"channel": "wechat", "event_type": "bogus", "merchant_id": f.merchantID}), nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "非法事件类型")
	w = f.do(t, "POST", "/v1/share-events", "", t11JSON(map[string]any{"channel": "wechat", "event_type": "click", "merchant_id": "TEST_NOT_EXISTS_MERCHANT"}), nil)
	t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "事件关联不存在商户")
	// 分享创建事件同样按服务端确定性 dedup_key 幂等：仅 1 条
	t09Equal(t, "share_created 事件条数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM share_event WHERE event_type = 'share_created'"), 1)

	// 累计：share_event 5 条（view/click/booking/landing/share），event_log 对应 5 条
	t09Equal(t, "share_event 总数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM share_event"), 5)
	t09Equal(t, "分享 event_log 总数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM event_log WHERE dedup_key LIKE 'share_event:%'"), 5)

	// 内容统计聚合：浏览 2（token view + landing）、分享 1（convert）
	w = f.do(t, "GET", "/v1/content?merchant_id="+f.merchantID, "", "", nil)
	t09ExpectOK(t, w, http.StatusOK, "内容统计列表")
	cl := t09Decode[t09Page[t11ContentResp]](t, w, "内容统计列表")
	cc := t11FindContent(t, cl.Items, contentID)
	if cc == nil || cc.Stats == nil {
		t.Fatalf("内容统计缺失: %+v", cl.Items)
	}
	t09Equal(t, "内容浏览统计", t10DerefInt(cc.Stats.Views), 2)
	t09Equal(t, "内容分享统计", t10DerefInt(cc.Stats.Shares), 1)
	t09Equal(t, "内容点赞统计", t10DerefInt(cc.Stats.Likes), 0)
}

// TestT11FeatureSwitches 覆盖 content.creation、content.publish、co_creation.enabled、review.enabled 关闭后的行为符合开关定义。
func TestT11FeatureSwitches(t *testing.T) {
	e := t11Setup(t)
	f := e.f
	gdb := e.gdb
	owner := f.tokens["owner"]
	cust := f.tokens["customer"]
	cust2 := f.tokens["customer2"]

	// 预置数据：已发布内容、共创提议、已核销订单与 1 条评价
	w := f.do(t, "POST", "/v1/merchant/contents", owner, `{"type":"note","title":"TEST_开关内容"}`, nil)
	t09ExpectOK(t, w, http.StatusCreated, "预置已发布内容")
	contentID := t09Decode[t11ContentResp](t, w, "预置已发布内容").ID
	w = f.do(t, "POST", "/v1/ideas", cust, `{"merchant_id":"`+f.merchantID+`","title":"TEST_开关提议","description":"TEST_开关描述"}`, nil)
	t09ExpectOK(t, w, http.StatusCreated, "预置共创提议")
	ideaID := t09Decode[t11IdeaResp](t, w, "预置共创提议").ID
	b1, _ := e.redeemedBooking(t, "TEST_T11_SW_REVIEW_1")
	_, _ = e.redeemedBooking(t, "TEST_T11_SW_REVIEW_2")
	w = f.do(t, "POST", "/v1/bookings/"+b1+"/review", cust, `{"rating":5,"content":"TEST_开关评价"}`, nil)
	t09ExpectOK(t, w, http.StatusCreated, "预置评价")
	reviewID := t09Decode[t11ReviewResp](t, w, "预置评价").ID

	// ---- content.creation 关闭：写入与上传/编辑均 403，只读放行 ----
	w = f.t05PutFlag(t, "global", "", featureflag.ContentCreation, false, "TEST_关闭内容创作")
	t09ExpectOK(t, w, http.StatusOK, "关闭 content.creation")
	w = f.do(t, "POST", "/v1/content", owner, `{"type":"note","title":"TEST_禁止创作"}`, nil)
	_, det := t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "content.creation 关闭时创建内容")
	t09Equal(t, "创建禁用 feature_key", det["feature_key"], featureflag.ContentCreation)
	w = f.do(t, "POST", "/v1/merchant/contents", owner, `{"type":"note","title":"TEST_禁止创作"}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "content.creation 关闭时商户创建内容")
	w = f.do(t, "PATCH", "/v1/content/"+contentID, owner, `{"title":"TEST_禁止编辑"}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "content.creation 关闭时编辑内容")
	w = f.do(t, "POST", "/v1/merchant/media/upload-url", owner, `{"filename":"a.png","media_type":"image","mime_type":"image/png","size_bytes":10}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "content.creation 关闭时申请上传")
	w = f.do(t, "GET", "/v1/content?merchant_id="+f.merchantID, "", "", nil)
	t09ExpectOK(t, w, http.StatusOK, "content.creation 关闭时公开内容只读")
	cl := t09Decode[t09Page[t11ContentResp]](t, w, "content.creation 关闭时公开内容只读")
	if t11FindContent(t, cl.Items, contentID) == nil {
		t.Errorf("关闭 content.creation 不应隐藏已有内容")
	}
	w = f.do(t, "GET", "/v1/merchant/contents", owner, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "content.creation 关闭时商户内容只读")
	w = f.t05PutFlag(t, "global", "", featureflag.ContentCreation, true, "TEST_恢复内容创作")
	t09ExpectOK(t, w, http.StatusOK, "恢复 content.creation")

	// ---- content.publish 关闭：发布被阻止，草稿与已有内容保留 ----
	w = f.t05PutFlag(t, "global", "", featureflag.ContentPublish, false, "TEST_关闭内容发布")
	t09ExpectOK(t, w, http.StatusOK, "关闭 content.publish")
	w = f.do(t, "POST", "/v1/content", owner, `{"type":"note","title":"TEST_禁止发布"}`, nil)
	_, det = t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "content.publish 关闭时创建并发布")
	t09Equal(t, "发布禁用 feature_key", det["feature_key"], featureflag.ContentPublish)
	w = f.do(t, "POST", "/v1/merchant/contents", owner, `{"type":"note","title":"TEST_禁止发布"}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "content.publish 关闭时商户发布")
	w = f.do(t, "POST", "/v1/merchant/contents", owner, `{"type":"note","title":"TEST_关闭期草稿","draft":true}`, nil)
	t09ExpectOK(t, w, http.StatusCreated, "content.publish 关闭时保存草稿")
	draftID := t09Decode[t11ContentResp](t, w, "content.publish 关闭时保存草稿").ID
	w = f.do(t, "PATCH", "/v1/content/"+draftID, owner, `{"draft":false}`, nil)
	_, det = t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "content.publish 关闭时发布草稿")
	t09Equal(t, "发布草稿禁用 feature_key", det["feature_key"], featureflag.ContentPublish)
	t09Equal(t, "草稿状态保持", t09QueryStr(t, gdb, "SELECT review_status AS v FROM content_post WHERE id = ?", draftID), "draft")
	w = f.do(t, "GET", "/v1/content?merchant_id="+f.merchantID, "", "", nil)
	t09ExpectOK(t, w, http.StatusOK, "content.publish 关闭时已有内容仍可读")
	cl2 := t09Decode[t09Page[t11ContentResp]](t, w, "content.publish 关闭时已有内容仍可读")
	if t11FindContent(t, cl2.Items, contentID) == nil {
		t.Errorf("关闭 content.publish 不应隐藏已发布内容")
	}
	w = f.t05PutFlag(t, "global", "", featureflag.ContentPublish, true, "TEST_恢复内容发布")
	t09ExpectOK(t, w, http.StatusOK, "恢复 content.publish")

	// ---- co_creation.enabled 关闭：只读绕过，顾客写入与商户响应均被阻止 ----
	w = f.t05PutFlag(t, "global", "", featureflag.CoCreationEnabled, false, "TEST_关闭共创")
	t09ExpectOK(t, w, http.StatusOK, "关闭 co_creation.enabled")
	w = f.do(t, "GET", "/v1/ideas?merchant_id="+f.merchantID, "", "", nil)
	t09ExpectOK(t, w, http.StatusOK, "co_creation 关闭时公开列表只读")
	il := t09Decode[t09Page[t11IdeaResp]](t, w, "co_creation 关闭时公开列表只读")
	t09Equal(t, "co_creation 关闭时列表仍有提议", il.Total, 1)
	w = f.do(t, "GET", "/v1/ideas/"+ideaID, "", "", nil)
	t09ExpectOK(t, w, http.StatusOK, "co_creation 关闭时提议详情只读")
	w = f.do(t, "GET", "/v1/merchant/ideas", owner, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "co_creation 关闭时商户提议列表只读")
	w = f.do(t, "POST", "/v1/ideas", cust, `{"merchant_id":"`+f.merchantID+`","title":"TEST_禁用提议","description":"TEST_描述"}`, nil)
	_, det = t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "co_creation 关闭时提交提议")
	t09Equal(t, "共创禁用 feature_key", det["feature_key"], featureflag.CoCreationEnabled)
	w = f.do(t, "POST", "/v1/ideas/"+ideaID+"/votes", cust, "", nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "co_creation 关闭时投票")
	w = f.do(t, "DELETE", "/v1/ideas/"+ideaID+"/votes", cust, "", nil)
	_, det = t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "co_creation 关闭时取消投票")
	t09Equal(t, "取消投票禁用 feature_key", det["feature_key"], featureflag.CoCreationEnabled)
	w = f.do(t, "POST", "/v1/ideas/"+ideaID+"/comments", cust, `{"content":"TEST_禁用评论"}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "co_creation 关闭时评论")
	w = f.do(t, "POST", "/v1/merchant/ideas/"+ideaID+"/reply", owner, `{"content":"TEST_禁用回复"}`, nil)
	_, det = t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "co_creation 关闭时商户回复")
	t09Equal(t, "商户回复禁用 feature_key", det["feature_key"], featureflag.CoCreationEnabled)
	w = f.do(t, "POST", "/v1/merchant/ideas/"+ideaID+"/accept", owner, "", nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "co_creation 关闭时采纳")
	w = f.do(t, "POST", "/v1/merchant/ideas/"+ideaID+"/reject", owner, "", nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "co_creation 关闭时驳回")
	w = f.do(t, "POST", "/v1/merchant/ideas/"+ideaID+"/trial", owner, "", nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "co_creation 关闭时试做")
	w = f.do(t, "POST", "/v1/merchant/ideas/"+ideaID+"/launch", owner, `{"dish_id":"TEST_DISH","consent_record":"TEST_同意"}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "co_creation 关闭时上架")
	t09Equal(t, "co_creation 关闭后状态不变", t09QueryStr(t, gdb, "SELECT status AS v FROM co_creation_idea WHERE id = ?", ideaID), "submitted")
	t09Equal(t, "co_creation 关闭无采纳审计", f.countAudit(t, "idea.accepted", ""), int64(0))
	w = f.t05PutFlag(t, "global", "", featureflag.CoCreationEnabled, true, "TEST_恢复共创")
	t09ExpectOK(t, w, http.StatusOK, "恢复 co_creation.enabled")
	// 恢复后写入立即生效
	w = f.do(t, "POST", "/v1/ideas/"+ideaID+"/votes", cust, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "恢复后投票")
	w = f.do(t, "DELETE", "/v1/ideas/"+ideaID+"/votes", cust, "", nil)
	t09ExpectOK(t, w, http.StatusNoContent, "恢复后取消投票")

	// ---- review.enabled 关闭：提交与互动被阻止，已有评价可读保留 ----
	w = f.t05PutFlag(t, "global", "", featureflag.ReviewEnabled, false, "TEST_关闭评价")
	t09ExpectOK(t, w, http.StatusOK, "关闭 review.enabled")
	w = f.do(t, "POST", "/v1/bookings/"+b1+"/review", cust, `{"rating":4}`, nil)
	_, det = t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "review.enabled 关闭时提交评价")
	t09Equal(t, "评价禁用 feature_key", det["feature_key"], featureflag.ReviewEnabled)
	w = f.do(t, "POST", "/v1/bookings/"+b1+"/review", cust, `{"rating":5,"content":"TEST_重复"}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "review.enabled 关闭时中间件先于业务校验拒绝")
	w = f.do(t, "POST", "/v1/reviews/"+reviewID+"/reactions", cust2, `{"type":"like"}`, nil)
	_, det = t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "review.enabled 关闭时评价互动")
	t09Equal(t, "评价互动禁用 feature_key", det["feature_key"], featureflag.ReviewEnabled)
	w = f.do(t, "POST", "/v1/merchant/reviews/"+reviewID+"/reply", owner, `{"content":"TEST_禁用回复"}`, nil)
	_, det = t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "review.enabled 关闭时商户回复")
	t09Equal(t, "商户评价回复禁用 feature_key", det["feature_key"], featureflag.ReviewEnabled)
	w = f.do(t, "GET", "/v1/merchant/reviews", owner, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "review.enabled 关闭时评价列表只读")
	rl := t09Decode[t09Page[t11ReviewResp]](t, w, "review.enabled 关闭时评价列表只读")
	if rl.Total != 1 || rl.Items[0].ID != reviewID || rl.Items[0].Status != "approved" {
		t.Errorf("关闭 review.enabled 后已有评价应保留: %+v", rl)
	}
	t09Equal(t, "review.enabled 关闭后评价仍 published", t09QueryStr(t, gdb, "SELECT status AS v FROM review WHERE id = ?", reviewID), "published")
	w = f.t05PutFlag(t, "global", "", featureflag.ReviewEnabled, true, "TEST_恢复评价")
	t09ExpectOK(t, w, http.StatusOK, "恢复 review.enabled")
	w = f.do(t, "POST", "/v1/reviews/"+reviewID+"/reactions", cust2, `{"type":"like"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "恢复后评价互动")
	w = f.do(t, "POST", "/v1/merchant/reviews/"+reviewID+"/reply", owner, `{"content":"TEST_恢复回复"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "恢复后商户回复")
}
