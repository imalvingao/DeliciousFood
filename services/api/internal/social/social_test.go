package social

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
)

func TestMediaStatusMapping(t *testing.T) {
	cases := map[string]httpapi.MediaAssetStatus{
		MediaStatusUploading: httpapi.MediaAssetStatusPending,
		MediaStatusReady:     httpapi.MediaAssetStatusReady,
		MediaStatusRejected:  httpapi.MediaAssetStatusFailed,
		MediaStatusDeleted:   httpapi.MediaAssetStatusFailed,
		"unknown":            httpapi.MediaAssetStatusPending,
	}
	for in, want := range cases {
		if got := mapMediaStatusToDTO(in); got != want {
			t.Errorf("mapMediaStatusToDTO(%q)=%q want=%q", in, got, want)
		}
	}
}

func TestContentAndReviewStatusMapping(t *testing.T) {
	if got := mapContentReviewStatusToDTO(ContentReviewDraft); got != httpapi.ReviewStatusPending {
		t.Errorf("draft -> %q", got)
	}
	if got := mapContentReviewStatusToDTO(ContentReviewPending); got != httpapi.ReviewStatusPending {
		t.Errorf("pending -> %q", got)
	}
	if got := mapContentReviewStatusToDTO(ContentReviewApproved); got != httpapi.ReviewStatusApproved {
		t.Errorf("approved -> %q", got)
	}
	if got := mapContentReviewStatusToDTO(ContentReviewRejected); got != httpapi.ReviewStatusRejected {
		t.Errorf("rejected -> %q", got)
	}
	if got := mapContentReviewStatusToDTO(ContentReviewHidden); got != httpapi.ReviewStatusRejected {
		t.Errorf("hidden -> %q", got)
	}
	if got := mapReviewStatusToDTO(ReviewStatusPublished); got != httpapi.ReviewStatusApproved {
		t.Errorf("published -> %q", got)
	}
	if got := mapReviewStatusToDTO(ReviewStatusHidden); got != httpapi.ReviewStatusRejected {
		t.Errorf("hidden -> %q", got)
	}
	if got := mapReviewStatusToDTO(ReviewStatusPending); got != httpapi.ReviewStatusPending {
		t.Errorf("pending -> %q", got)
	}
}

func TestModerationStatusAndResolutionMapping(t *testing.T) {
	if got := mapModerationStatusToDTO(ModerationStatusOpen); got != httpapi.ModerationCaseStatusOpen {
		t.Errorf("open -> %q", got)
	}
	if got := mapModerationStatusToDTO(ModerationStatusAppealed); got != httpapi.ModerationCaseStatusAppealed {
		t.Errorf("appealed -> %q", got)
	}
	for _, s := range []string{ModerationStatusResolved, ModerationStatusUpheld, ModerationStatusRejected, "weird"} {
		if got := mapModerationStatusToDTO(s); got != httpapi.ModerationCaseStatusResolved {
			t.Errorf("%q -> %q", s, got)
		}
	}
	if got := mapModerationResolutionToDTO(nil); got != nil {
		t.Errorf("nil resolution -> %v", got)
	}
	empty := ""
	if got := mapModerationResolutionToDTO(&empty); got != nil {
		t.Errorf("empty resolution -> %v", got)
	}
	u := ResolutionUphold
	if got := mapModerationResolutionToDTO(&u); got == nil || *got != httpapi.ModerationCaseResolutionUphold {
		t.Errorf("uphold -> %v", got)
	}
	bad := "bogus"
	if got := mapModerationResolutionToDTO(&bad); got != nil {
		t.Errorf("bogus resolution -> %v", got)
	}
}

func TestModerationTargetMapping(t *testing.T) {
	if got := mapModerationTargetToDTO(ModerationTargetContentPost); got != "content" {
		t.Errorf("content_post -> %q", got)
	}
	if got := mapModerationTargetToDTO(ModerationTargetUserReport); got != "user" {
		t.Errorf("user_report -> %q", got)
	}
	if got := mapModerationTargetToDTO("review"); got != "review" {
		t.Errorf("review -> %q", got)
	}
	valid := map[string]string{
		"content": "content_post", "content_post": "content_post",
		"review": "review", "comment": "comment", "idea": "idea",
		"merchant": "merchant", "user": "user_report", "user_report": "user_report", "media": "media",
	}
	for in, want := range valid {
		got, ok := mapModerationTargetFromAPI(in)
		if !ok || got != want {
			t.Errorf("mapModerationTargetFromAPI(%q)=%q,%v want=%q", in, got, ok, want)
		}
	}
	if _, ok := mapModerationTargetFromAPI("booking"); ok {
		t.Errorf("booking 不应是合法举报类型")
	}
}

func TestIdeaStatusMappingAndFilter(t *testing.T) {
	if got := mapIdeaStatusToDTO(IdeaStatusUnderReview); got != httpapi.CoCreationIdeaStatusVoting {
		t.Errorf("under_review -> %q", got)
	}
	for _, s := range []string{IdeaStatusSubmitted, IdeaStatusAccepted, IdeaStatusRejected, IdeaStatusTrial, IdeaStatusLaunched, IdeaStatusArchived} {
		if got := mapIdeaStatusToDTO(s); string(got) != s {
			t.Errorf("mapIdeaStatusToDTO(%q)=%q", s, got)
		}
	}
	db, ok := mapIdeaStatusFilter("voting")
	if !ok || db != IdeaStatusUnderReview {
		t.Errorf("voting filter -> %q,%v", db, ok)
	}
	db, ok = mapIdeaStatusFilter("launched")
	if !ok || db != IdeaStatusLaunched {
		t.Errorf("launched filter -> %q,%v", db, ok)
	}
	if _, ok := mapIdeaStatusFilter("bogus"); ok {
		t.Errorf("bogus filter 应非法")
	}
	if db, ok := mapIdeaStatusFilter("  "); ok || db != "" {
		t.Errorf("空白 filter 应返回空且 ok")
	}
}

func TestContentTypeAndReactionValidators(t *testing.T) {
	for _, s := range []string{ContentTypeAnnouncement, ContentTypeDishStory, ContentTypeEvent, ContentTypeNote, ContentTypeVideo} {
		if !validContentType(s) {
			t.Errorf("validContentType(%q) false", s)
		}
	}
	if validContentType("poster") || validContentType("") {
		t.Errorf("非法内容类型被接受")
	}
	for _, c := range []struct{ in, want string }{
		{"", ReactionTypeLike}, {"like", ReactionTypeLike}, {" useful ", ReactionTypeUseful}, {"helpful", ReactionTypeUseful},
	} {
		got, ok := normalizeReactionType(c.in)
		if !ok || got != c.want {
			t.Errorf("normalizeReactionType(%q)=%q,%v want=%q", c.in, got, ok, c.want)
		}
	}
	if _, ok := normalizeReactionType("dislike"); ok {
		t.Errorf("dislike 不应被接受")
	}
	if !validReactionType("") || !validReactionType("like") || !validReactionType("useful") {
		t.Errorf("validReactionType 误拒合法类型")
	}
	if validReactionType("helpful") {
		t.Errorf("validReactionType(helpful) 应为 false（由 normalizeReactionType 兼容）")
	}
}

func TestJSONAndPointerHelpers(t *testing.T) {
	if got := parseStringArray(nil); len(got) != 0 || got == nil {
		t.Errorf("nil -> %v", got)
	}
	if got := parseStringArray([]byte(`["a","b"]`)); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Errorf("parse -> %v", got)
	}
	if got := parseStringArray([]byte(`not-json`)); len(got) != 0 || got == nil {
		t.Errorf("bad json -> %v", got)
	}
	if got := parseStringArray([]byte(`null`)); len(got) != 0 || got == nil {
		t.Errorf("null json -> %v", got)
	}
	if b := marshalJSON(map[string]any{"a": 1}); string(b) != `{"a":1}` {
		t.Errorf("marshal -> %s", b)
	}
	if timePtr(time.Time{}) != nil {
		t.Errorf("zero time 应返回 nil")
	}
	now := time.Now().UTC()
	if p := timePtr(now); p == nil || !p.Equal(now) {
		t.Errorf("timePtr 错误: %v", p)
	}
	if timePtrIf(nil) != nil {
		t.Errorf("timePtrIf(nil) 应为 nil")
	}
}

func TestValidateMediaUpload(t *testing.T) {
	if e := validateMediaUpload("image", "image/jpeg", 1024); e != nil {
		t.Errorf("合法图片被拒: %v", e)
	}
	if e := validateMediaUpload("image", "image/jpg", 1024); e != nil {
		t.Errorf("image/jpg 别名应通过: %v", e)
	}
	if e := validateMediaUpload("video", "video/mp4", 1024); e != nil {
		t.Errorf("合法视频被拒: %v", e)
	}
	if e := validateMediaUpload("image", "application/pdf", 1024); e == nil || e.Code != apperr.CodeValidationFailed {
		t.Errorf("非法图片 MIME 应返回校验错误: %v", e)
	}
	if e := validateMediaUpload("video", "image/png", 1024); e == nil {
		t.Errorf("视频用图片 MIME 应被拒")
	}
	if e := validateMediaUpload("audio", "audio/mpeg", 1024); e == nil {
		t.Errorf("非法 media_type 应被拒")
	}
	if e := validateMediaUpload("image", "image/png", 0); e == nil {
		t.Errorf("size=0 应被拒")
	}
	if e := validateMediaUpload("image", "image/png", MaxImageBytes+1); e == nil {
		t.Errorf("图片超限应被拒")
	}
	if e := validateMediaUpload("image", "image/png", MaxImageBytes); e != nil {
		t.Errorf("图片等于上限应通过: %v", e)
	}
	if e := validateMediaUpload("video", "video/mp4", MaxVideoBytes+1); e == nil {
		t.Errorf("视频超限应被拒")
	}
	if e := validateMediaUpload("image", "", 10); e == nil {
		t.Errorf("空 MIME 应被拒")
	}
}

func TestSafeFilename(t *testing.T) {
	cases := map[string]string{
		"":                  "file",
		"   ":               "file",
		"photo.png":         "photo.png",
		"../etc/passwd":     "passwd",
		"dir\\sub\\a b.jpg": "a_b.jpg",
		"中文 名称.jpeg":        "_____.jpeg",
		"....":              "file",
		"a/b/c.PNG":         "c.PNG",
	}
	for in, want := range cases {
		if got := safeFilename(in); got != want {
			t.Errorf("safeFilename(%q)=%q want=%q", in, got, want)
		}
	}
	long := strings.Repeat("a", 120) + ".png"
	got := safeFilename(long)
	if len(got) > 80 || !strings.HasSuffix(got, ".png") {
		t.Errorf("长文件名截断异常: %q len=%d", got, len(got))
	}
	if strings.ContainsAny(got, "/\\") {
		t.Errorf("文件名含路径分隔符: %q", got)
	}
}

func TestNormalizeModerationResolution(t *testing.T) {
	cases := []struct {
		in          string
		ok          bool
		status, res string
		effect      string
	}{
		{"uphold", true, ModerationStatusUpheld, ResolutionUphold, "hide"},
		{" hide ", true, ModerationStatusResolved, ResolutionHide, "hide"},
		{"reject", true, ModerationStatusRejected, ResolutionReject, "restore"},
		{"restore", true, ModerationStatusResolved, ResolutionRestore, "restore"},
		{"approve", true, ModerationStatusResolved, ResolutionRestore, "restore"},
		{"reject_content", true, ModerationStatusRejected, ResolutionReject, "reject_content"},
		{"unknown", false, "", "", ""},
		{"", false, "", "", ""},
	}
	for _, c := range cases {
		o, ok := normalizeModerationResolution(c.in)
		if ok != c.ok {
			t.Errorf("normalizeModerationResolution(%q) ok=%v want=%v", c.in, ok, c.ok)
			continue
		}
		if !ok {
			continue
		}
		if o.DBStatus != c.status || o.Resolution != c.res || o.TargetEffect != c.effect {
			t.Errorf("normalizeModerationResolution(%q)=%+v want status=%s res=%s effect=%s", c.in, o, c.status, c.res, c.effect)
		}
	}
}

func TestNormalizeContentReviewResolution(t *testing.T) {
	cases := []struct {
		in    string
		ok    bool
		cstat string
		eff   string
	}{
		{"approve", true, ContentReviewApproved, "restore"},
		{"restore", true, ContentReviewApproved, "restore"},
		{"hide", true, ContentReviewHidden, "hide"},
		{"uphold", true, ContentReviewHidden, "hide"},
		{"reject", true, ContentReviewRejected, "reject_content"},
		{"reject_content", true, ContentReviewRejected, "reject_content"},
		{"nope", false, "", ""},
	}
	for _, c := range cases {
		st, o, ok := normalizeContentReviewResolution(c.in)
		if ok != c.ok {
			t.Errorf("%q ok=%v want=%v", c.in, ok, c.ok)
			continue
		}
		if !ok {
			continue
		}
		if st != c.cstat || o.TargetEffect != c.eff {
			t.Errorf("%q => status=%s effect=%s", c.in, st, o.TargetEffect)
		}
	}
}

func TestNormalizeAppealDecision(t *testing.T) {
	cases := []struct {
		decision, orig string
		ok             bool
		status, res    string
		effect         string
	}{
		{"restore", ResolutionUphold, true, ModerationStatusResolved, ResolutionRestore, "restore"},
		{"approve", ResolutionUphold, true, ModerationStatusResolved, ResolutionRestore, "restore"},
		{"overturn", ResolutionHide, true, ModerationStatusResolved, ResolutionRestore, "restore"},
		{"grant", ResolutionReject, true, ModerationStatusResolved, ResolutionRestore, "restore"},
		{"hide", ResolutionUphold, true, ModerationStatusResolved, ResolutionHide, "hide"},
		{"reject_content", ResolutionUphold, true, ModerationStatusResolved, ResolutionHide, "reject_content"},
		{"uphold", ResolutionUphold, true, ModerationStatusUpheld, ResolutionUphold, "hide"},
		{"reject", ResolutionUphold, true, ModerationStatusRejected, ResolutionReject, "hide"},
		{"deny", ResolutionHide, true, ModerationStatusRejected, ResolutionReject, "hide"},
		{"dismiss", ResolutionReject, true, ModerationStatusRejected, ResolutionReject, "restore"},
		{"dismiss", ResolutionRestore, true, ModerationStatusRejected, ResolutionReject, "restore"},
		{"bogus", ResolutionUphold, false, "", "", ""},
	}
	for _, c := range cases {
		o, ok := normalizeAppealDecision(c.decision, c.orig)
		if ok != c.ok {
			t.Errorf("decision=%q ok=%v want=%v", c.decision, ok, c.ok)
			continue
		}
		if !ok {
			continue
		}
		if o.DBStatus != c.status || o.Resolution != c.res || o.TargetEffect != c.effect {
			t.Errorf("decision=%q orig=%q => %+v want status=%s res=%s effect=%s", c.decision, c.orig, o, c.status, c.res, c.effect)
		}
	}
}

func TestCanTransitionIdea(t *testing.T) {
	allow := [][2]string{
		{IdeaStatusSubmitted, IdeaStatusAccepted},
		{IdeaStatusUnderReview, IdeaStatusAccepted},
		{IdeaStatusSubmitted, IdeaStatusRejected},
		{IdeaStatusUnderReview, IdeaStatusRejected},
		{IdeaStatusAccepted, IdeaStatusTrial},
		{IdeaStatusAccepted, IdeaStatusLaunched},
		{IdeaStatusTrial, IdeaStatusLaunched},
	}
	for _, p := range allow {
		if !canTransitionIdea(p[0], p[1]) {
			t.Errorf("应允许 %s -> %s", p[0], p[1])
		}
	}
	deny := [][2]string{
		{IdeaStatusSubmitted, IdeaStatusTrial},
		{IdeaStatusSubmitted, IdeaStatusLaunched},
		{IdeaStatusRejected, IdeaStatusAccepted},
		{IdeaStatusLaunched, IdeaStatusAccepted},
		{IdeaStatusTrial, IdeaStatusAccepted},
		{IdeaStatusAccepted, IdeaStatusAccepted},
		{IdeaStatusUnderReview, IdeaStatusTrial},
		{IdeaStatusAccepted, "bogus"},
	}
	for _, p := range deny {
		if canTransitionIdea(p[0], p[1]) {
			t.Errorf("应拒绝 %s -> %s", p[0], p[1])
		}
	}
}

func TestMapModerationStatusFilter(t *testing.T) {
	if got, ok := mapModerationStatusFilter(""); !ok || got != nil {
		t.Errorf("empty -> %v,%v", got, ok)
	}
	if got, ok := mapModerationStatusFilter("open"); !ok || len(got) != 1 || got[0] != ModerationStatusOpen {
		t.Errorf("open -> %v,%v", got, ok)
	}
	if got, ok := mapModerationStatusFilter("appealed"); !ok || len(got) != 1 || got[0] != ModerationStatusAppealed {
		t.Errorf("appealed -> %v,%v", got, ok)
	}
	got, ok := mapModerationStatusFilter("closed")
	if !ok || len(got) != 3 {
		t.Errorf("closed -> %v,%v", got, ok)
	}
	for _, s := range []string{ModerationStatusUpheld, ModerationStatusRejected, ModerationStatusResolved} {
		if g, ok := mapModerationStatusFilter(s); !ok || len(g) != 1 || g[0] != s {
			t.Errorf("%s -> %v,%v", s, g, ok)
		}
	}
	if _, ok := mapModerationStatusFilter("deleted"); ok {
		t.Errorf("deleted 不应合法")
	}
}

func TestShareHelpers(t *testing.T) {
	for _, ch := range []string{"miniapp", "moments", "other", "poster", "wechat"} {
		if !isValidShareChannel(ch) {
			t.Errorf("channel %q 应合法", ch)
		}
	}
	if isValidShareChannel("sms") || isValidShareChannel("") {
		t.Errorf("非法 channel 被接受")
	}

	type mt struct {
		api      string
		hasToken bool
		ok       bool
		db, log  string
	}
	for _, c := range []mt{
		{"share", false, true, ShareEventShareCreate, "share_created"},
		{"share", true, true, ShareEventShareCreate, "share_created"},
		{"view", true, true, ShareEventCardView, "share_card_viewed"},
		{"view", false, true, ShareEventLanding, "share_link_landing"},
		{"click", false, true, ShareEventClick, "share_link_click"},
		{"booking", true, true, ShareEventConvert, "share_converted"},
		{"unknown", false, false, "", ""},
	} {
		db, lg, ok := mapShareEventType(c.api, c.hasToken)
		if ok != c.ok || db != c.db || lg != c.log {
			t.Errorf("mapShareEventType(%q,%v)=%q,%q,%v want %q,%q,%v", c.api, c.hasToken, db, lg, ok, c.db, c.log, c.ok)
		}
	}

	meta := map[string]any{
		"openid": "o-secret", "OpenID": "x", "phone": "13800138000", "mobile": "1",
		"visitor_id": "v1", "session_key": "k", "access_token": "t", "token": "t",
		"dedup_key": "d1", "channel_detail": "keep",
	}
	clean := sanitizeShareMetadata(meta)
	if _, ok := clean["openid"]; ok {
		t.Errorf("openid 未过滤")
	}
	if _, ok := clean["phone"]; ok {
		t.Errorf("phone 未过滤")
	}
	if _, ok := clean["visitor_id"]; ok {
		t.Errorf("visitor_id 未过滤")
	}
	if clean["channel_detail"] != "keep" || clean["dedup_key"] != "d1" {
		t.Errorf("普通字段被误删: %v", clean)
	}
	if len(sanitizeShareMetadata(nil)) != 0 {
		t.Errorf("nil metadata 应返回空 map")
	}

	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if got := deriveShareDedupKey("m", "s", "u", "share_created", "tok", "wechat", now, map[string]any{"dedup_key": "abc"}); got != "share_event:dk:abc" {
		t.Errorf("dedup_key -> %q", got)
	}
	if got := deriveShareDedupKey("m", "s", "u", "share_created", "tok", "wechat", now, map[string]any{"client_event_id": "evt1"}); got != "share_event:cid:evt1" {
		t.Errorf("client_event_id -> %q", got)
	}
	// 显式 dedup_key 优先于 client_event_id
	if got := deriveShareDedupKey("m", "s", "u", "share_created", "tok", "wechat", now, map[string]any{"dedup_key": "abc", "client_event_id": "evt1"}); got != "share_event:dk:abc" {
		t.Errorf("优先级错误 -> %q", got)
	}
	long := strings.Repeat("x", 300)
	if got := deriveShareDedupKey("m", "s", "u", "share_created", "tok", "wechat", now, map[string]any{"dedup_key": long}); len(got) > 260 {
		t.Errorf("dedup key 过长: %d", len(got))
	}
	k1 := deriveShareDedupKey("m", "s", "u", "share_created", "tok", "wechat", now, nil)
	k2 := deriveShareDedupKey("m", "s", "u", "share_created", "tok", "wechat", now, nil)
	if k1 != k2 {
		t.Errorf("确定性去重键不一致: %q vs %q", k1, k2)
	}
	if !strings.HasPrefix(k1, "share_event:") || len(k1) != len("share_event:")+64 {
		t.Errorf("哈希去重键格式异常: %q", k1)
	}
	k3 := deriveShareDedupKey("m", "s", "u", "share_created", "tok2", "wechat", now, nil)
	if k1 == k3 {
		t.Errorf("不同 token 应产生不同去重键")
	}
	if strings.Contains(k1, "tok") {
		t.Errorf("去重键不应包含明文 token")
	}

	if got := payloadString(map[string]any{"a": " 1 ", "b": "2"}, "a", "b"); got != "1" {
		t.Errorf("payloadString -> %q", got)
	}
	if got := payloadString(map[string]any{"a": "  ", "b": "2"}, "a", "b"); got != "2" {
		t.Errorf("payloadString fallback -> %q", got)
	}
	if got := payloadString(nil, "a"); got != "" {
		t.Errorf("payloadString nil -> %q", got)
	}
}

func TestHashUserRefAndSHA(t *testing.T) {
	h := hashUserRef("visitor", "openid-secret-123")
	if len(h) != 64 {
		t.Fatalf("hash 长度=%d want=64", len(h))
	}
	if _, err := hex.DecodeString(h); err != nil {
		t.Fatalf("hash 不是合法 hex: %v", err)
	}
	if strings.Contains(h, "openid") || strings.Contains(h, "secret") {
		t.Errorf("hash 泄露原文")
	}
	if h != hashUserRef("visitor", "openid-secret-123") {
		t.Errorf("hash 不确定")
	}
	if h == hashUserRef("user", "openid-secret-123") {
		t.Errorf("不同前缀应得到不同哈希")
	}
	sum := sha256.Sum256([]byte("abc"))
	if sha256Hex("abc") != hex.EncodeToString(sum[:]) {
		t.Errorf("sha256Hex 错误")
	}
}

func TestTruncateAndAppendProgress(t *testing.T) {
	if got := truncateStr("abcdef", 3); got != "abc" {
		t.Errorf("truncate -> %q", got)
	}
	if got := truncateStr("abc", 10); got != "abc" {
		t.Errorf("truncate short -> %q", got)
	}
	if got := truncateTarget(strings.Repeat("z", 100)); len(got) != 64 {
		t.Errorf("truncateTarget len=%d", len(got))
	}
	var raw []byte
	for i := 0; i < 55; i++ {
		raw = appendProgress(raw, map[string]any{"event": "step", "seq": i})
	}
	var list []map[string]any
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatalf("progress json 解析失败: %v", err)
	}
	if len(list) != 50 {
		t.Errorf("progress 长度=%d want=50", len(list))
	}
	if list[0]["seq"] != float64(5) || list[49]["seq"] != float64(54) {
		t.Errorf("progress 应保留最近 50 条: first=%v last=%v", list[0]["seq"], list[49]["seq"])
	}
	// 损坏的历史 JSON 不应 panic，应从新写入开始。
	raw = appendProgress([]byte("not-json"), map[string]any{"event": "start"})
	if !strings.Contains(string(raw), "start") {
		t.Errorf("损坏 JSON 后 appendProgress 结果异常: %s", raw)
	}
}

func TestValidateContentCommonAndFilters(t *testing.T) {
	longBody := strings.Repeat("字", 20001)
	if e := validateContentCommon("", ContentTypeNote, nil, nil, nil); e == nil {
		t.Errorf("空标题应被拒")
	}
	if e := validateContentCommon("title", "bad", nil, nil, nil); e == nil {
		t.Errorf("非法类型应被拒")
	}
	if e := validateContentCommon("title", ContentTypeNote, &longBody, nil, nil); e == nil {
		t.Errorf("超长正文应被拒")
	}
	if e := validateContentCommon("title", ContentTypeNote, nil, make([]string, 21), nil); e == nil {
		t.Errorf("媒体超过 20 应被拒")
	}
	if e := validateContentCommon("title", ContentTypeNote, nil, nil, make([]string, 21)); e == nil {
		t.Errorf("标签超过 20 应被拒")
	}
	if e := validateContentCommon("title", ContentTypeNote, nil, nil, []string{strings.Repeat("t", 51)}); e == nil {
		t.Errorf("标签超过 50 字应被拒")
	}
	okBody := "正文"
	if e := validateContentCommon("title", ContentTypeNote, &okBody, []string{"u"}, []string{"tag"}); e != nil {
		t.Errorf("合法内容被拒: %v", e)
	}
	if e := validateContentCommon(strings.Repeat("题", 201), ContentTypeNote, nil, nil, nil); e == nil {
		t.Errorf("标题超过 200 字应被拒")
	}

	if got, e := validateContentTypeFilter("note"); e != nil || got != "note" {
		t.Errorf("type filter -> %q,%v", got, e)
	}
	if _, e := validateContentTypeFilter("bad"); e == nil {
		t.Errorf("非法 type filter 应被拒")
	}
	for _, s := range []string{ContentReviewDraft, ContentReviewPending, ContentReviewApproved, ContentReviewRejected, ContentReviewHidden} {
		if _, e := validateContentReviewStatusFilter(s); e != nil {
			t.Errorf("review_status %q 应合法: %v", s, e)
		}
	}
	if _, e := validateContentReviewStatusFilter("published"); e == nil {
		t.Errorf("非法 review_status 应被拒")
	}
}

func TestPageOffsetLimit(t *testing.T) {
	p := Page{Page: 3, PageSize: 20}
	if p.Offset() != 40 || p.Limit() != 20 {
		t.Errorf("Page(3,20) offset=%d limit=%d", p.Offset(), p.Limit())
	}
}

func TestNormalizeMime(t *testing.T) {
	if got := normalizeMime(" Image/JPG ; charset=x "); got != "image/jpeg" {
		t.Errorf("normalizeMime -> %q", got)
	}
	if got := normalizeMime("VIDEO/MP4;codecs=x"); got != "video/mp4" {
		t.Errorf("normalizeMime -> %q", got)
	}
}
