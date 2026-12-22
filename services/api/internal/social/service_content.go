package social

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/audit"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/featureflag"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/storage"
	"github.com/imalvingao/DeliciousFood/services/api/internal/user"
)

// ---- 媒体上传 ----

// MediaUploadInput 是申请媒体上传地址的输入。
type MediaUploadInput struct {
	Filename  string
	MediaType string
	MimeType  string
	SizeBytes int64
}

// normalizeMime 归一化 MIME（小写、去参数、常见别名）。
func normalizeMime(m string) string {
	m = strings.ToLower(strings.TrimSpace(m))
	if i := strings.Index(m, ";"); i >= 0 {
		m = strings.TrimSpace(m[:i])
	}
	switch m {
	case "image/jpg", "image/pjpeg":
		return "image/jpeg"
	default:
		return m
	}
}

// validateMediaUpload 校验上传声明（纯函数）。
func validateMediaUpload(mediaType, mime string, size int64) *apperr.E {
	kind := strings.ToLower(strings.TrimSpace(mediaType))
	mime = normalizeMime(mime)
	var max int64
	switch kind {
	case MediaKindImage:
		max = MaxImageBytes
		if !allowedImageMimes[mime] {
			return apperr.Validation("图片 MIME 类型不受支持")
		}
	case MediaKindVideo:
		max = MaxVideoBytes
		if !allowedVideoMimes[mime] {
			return apperr.Validation("视频 MIME 类型不受支持")
		}
	default:
		return apperr.Validation("media_type 需为 image 或 video")
	}
	if size <= 0 {
		return apperr.Validation("文件大小必须大于 0")
	}
	if size > max {
		return apperr.Validation("文件大小超出限制")
	}
	return nil
}

var allowedImageMimes = map[string]bool{
	"image/jpeg": true, "image/png": true, "image/webp": true,
	"image/gif": true, "image/heic": true, "image/heif": true,
}

var allowedVideoMimes = map[string]bool{
	"video/mp4": true, "video/quicktime": true, "video/webm": true,
}

// safeFilename 生成安全的存储文件名（仅保留字母数字 . _ -，防止路径穿越）。
func safeFilename(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "file"
	}
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	out := strings.Trim(b.String(), ".")
	if out == "" {
		out = "file"
	}
	if len(out) > 80 {
		ext := filepath.Ext(out)
		if len(ext) > 12 {
			ext = ""
		}
		out = out[:80-len(ext)] + ext
	}
	return out
}

// UploadMediaURL 申请媒体上传预签名地址并创建 media_asset（status=uploading）。
func (s *Service) UploadMediaURL(ctx context.Context, actor Actor, access *user.MerchantAccess, in MediaUploadInput) (*MediaAssetRow, storage.PresignResult, *apperr.E) {
	if appErr := requireContentPermission(access); appErr != nil {
		return nil, storage.PresignResult{}, appErr
	}
	kind := strings.ToLower(strings.TrimSpace(in.MediaType))
	mime := normalizeMime(in.MimeType)
	if appErr := validateMediaUpload(kind, mime, in.SizeBytes); appErr != nil {
		return nil, storage.PresignResult{}, appErr
	}
	merchant, appErr := s.merchantRow(ctx, access.MerchantID)
	if appErr != nil {
		return nil, storage.PresignResult{}, appErr
	}
	id := newID()
	key := "media/" + access.MerchantID + "/" + id + "/" + safeFilename(in.Filename)
	presign, err := s.store.PresignPut(ctx, key, mime, in.SizeBytes, storage.PresignTTL)
	if err != nil {
		return nil, storage.PresignResult{}, mapStorageErr(err)
	}
	now := s.now()
	cityID := merchant.CityID
	merchantID := access.MerchantID
	row := &MediaAssetRow{
		ID: id, OwnerUserID: actor.UserID, MerchantID: &merchantID, CityID: &cityID,
		Kind: kind, StorageKey: key, Mime: mime, SizeBytes: in.SizeBytes,
		Status: MediaStatusUploading, ModerationStatus: MediaModerationPending,
		CreatedAt: now, UpdatedAt: now,
	}
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		if err := s.repo.CreateMedia(ctx, row); err != nil {
			return err
		}
		ev := actor.event("merchant", merchantID, "media.upload_url", "media_asset", row.ID, nil, map[string]any{
			"media_id": row.ID, "storage_key": key, "kind": kind, "mime_type": mime, "size_bytes": in.SizeBytes,
		})
		return audit.Record(ctx, tx, ev)
	})
	if txErr != nil {
		return nil, storage.PresignResult{}, apperr.From(txErr)
	}
	return row, presign, nil
}

func mapStorageErr(err error) *apperr.E {
	if err == nil {
		return nil
	}
	var ae *apperr.E
	if errors.As(err, &ae) && ae != nil {
		return ae
	}
	if errors.Is(err, storage.ErrObjectNotFound) {
		return apperr.RuleViolation("上传文件不存在或未完成")
	}
	return apperr.DependencyUnavailable("对象存储不可用")
}

// CompleteMedia 确认媒体上传完成：校验大小/MIME/SHA-256，通过后置 ready。
func (s *Service) CompleteMedia(ctx context.Context, actor Actor, access *user.MerchantAccess, mediaID, sha256Declared string) (*MediaAssetRow, *apperr.E) {
	if appErr := requireContentPermission(access); appErr != nil {
		return nil, appErr
	}
	media, err := s.repo.GetMediaByID(ctx, mediaID)
	if err != nil {
		return nil, dbErr(err)
	}
	if media == nil || media.MerchantID == nil || *media.MerchantID != access.MerchantID {
		return nil, apperr.NotFound("媒体不存在")
	}
	if media.Status == MediaStatusReady {
		return media, nil
	}
	if media.Status == MediaStatusRejected || media.Status == MediaStatusDeleted {
		return nil, apperr.InvalidStateTransition(media.Status, MediaStatusReady, "媒体状态不可确认")
	}
	info, statErr := s.store.Stat(ctx, media.StorageKey)
	if statErr != nil {
		if errors.Is(statErr, storage.ErrObjectNotFound) {
			// 上传对象缺失：记录失败状态后返回 422。
			now := s.now()
			txErr := s.withTx(ctx, func(tx *gorm.DB) error {
				media.Status = MediaStatusRejected
				media.UpdatedAt = now
				if err := s.repo.UpdateMedia(ctx, media); err != nil {
					return err
				}
				ev := actor.event("merchant", access.MerchantID, "media.complete", "media_asset", media.ID,
					map[string]any{"status": MediaStatusUploading},
					map[string]any{"status": MediaStatusRejected, "reason": "object_not_found"})
				return audit.Record(ctx, tx, ev)
			})
			if txErr != nil {
				return nil, apperr.From(txErr)
			}
			return nil, apperr.RuleViolation("上传文件不存在或未完成")
		}
		return nil, mapStorageErr(statErr)
	}

	declaredMime := normalizeMime(media.Mime)
	actualMime := normalizeMime(info.MimeType)
	reason := ""
	switch {
	case sha256Declared != "" && !strings.EqualFold(strings.TrimSpace(sha256Declared), info.SHA256):
		reason = "文件 SHA-256 与声明不一致"
	case info.Size != media.SizeBytes:
		reason = "文件大小与声明不一致"
	case actualMime != declaredMime && actualMime != "application/octet-stream":
		reason = "文件 MIME 类型与声明不一致"
	}
	now := s.now()
	if reason != "" {
		txErr := s.withTx(ctx, func(tx *gorm.DB) error {
			media.Status = MediaStatusRejected
			media.UpdatedAt = now
			if err := s.repo.UpdateMedia(ctx, media); err != nil {
				return err
			}
			ev := actor.event("merchant", access.MerchantID, "media.complete", "media_asset", media.ID,
				map[string]any{"status": MediaStatusUploading},
				map[string]any{"status": MediaStatusRejected, "reason": reason})
			return audit.Record(ctx, tx, ev)
		})
		if txErr != nil {
			return nil, apperr.From(txErr)
		}
		return nil, apperr.RuleViolation(reason)
	}

	actualHash := info.SHA256
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		media.Status = MediaStatusReady
		media.SHA256 = &actualHash
		media.Mime = actualMime
		media.SizeBytes = info.Size
		media.UpdatedAt = now
		if err := s.repo.UpdateMedia(ctx, media); err != nil {
			return err
		}
		ev := actor.event("merchant", access.MerchantID, "media.complete", "media_asset", media.ID,
			map[string]any{"status": MediaStatusUploading},
			map[string]any{"status": MediaStatusReady, "sha256": contentSHA(info.SHA256), "size_bytes": info.Size, "mime_type": actualMime})
		return audit.Record(ctx, tx, ev)
	})
	if txErr != nil {
		return nil, apperr.From(txErr)
	}
	return media, nil
}

// contentSHA 在审计明细中保留完整 SHA-256（非敏感校验值）。
func contentSHA(v string) string { return v }

// checkCoCreation 校验商家作用域 co_creation.enabled 开关。
func (s *Service) checkCoCreation(ctx context.Context, merchantID string) *apperr.E {
	m, appErr := s.merchantRow(ctx, merchantID)
	if appErr != nil {
		return appErr
	}
	return s.checkFeature(ctx, merchantScope(m), featureflag.CoCreationEnabled)
}

// ---- 内容发布 ----

// ContentInput 是创建内容的输入。
type ContentInput struct {
	Title     string
	Type      string
	Body      *string
	MediaURLs []string
	Tags      []string
	Draft     *bool
}

// ContentPatch 是更新内容的输入（nil 表示未提供）。
type ContentPatch struct {
	Title     *string
	Type      *string
	Body      *string
	BodySet   bool
	MediaURLs *[]string
	Tags      *[]string
	Draft     *bool
}

func validateContentCommon(title, typ string, body *string, mediaURLs, tags []string) *apperr.E {
	if strings.TrimSpace(title) == "" {
		return apperr.Validation("标题不能为空")
	}
	if len([]rune(title)) > 200 {
		return apperr.Validation("标题不能超过 200 字")
	}
	if !validContentType(typ) {
		return apperr.Validation("内容类型非法")
	}
	if body != nil && len([]rune(*body)) > 20000 {
		return apperr.Validation("正文不能超过 20000 字")
	}
	if len(mediaURLs) > 20 {
		return apperr.Validation("媒体数量不能超过 20 个")
	}
	if len(tags) > 20 {
		return apperr.Validation("标签数量不能超过 20 个")
	}
	for _, t := range tags {
		if len([]rune(t)) > 50 {
			return apperr.Validation("单个标签不能超过 50 字")
		}
	}
	return nil
}

// CreateContent 创建内容（草稿直接落 draft；发布需 content.publish 开关，按 moderation.auto_approve 决定是否先审）。
func (s *Service) CreateContent(ctx context.Context, actor Actor, access *user.MerchantAccess, in ContentInput) (*ContentPostRow, *apperr.E) {
	if appErr := requireContentPermission(access); appErr != nil {
		return nil, appErr
	}
	title := strings.TrimSpace(in.Title)
	typ := strings.TrimSpace(in.Type)
	var body *string
	if in.Body != nil && strings.TrimSpace(*in.Body) != "" {
		b := *in.Body
		body = &b
	}
	if appErr := validateContentCommon(title, typ, body, in.MediaURLs, in.Tags); appErr != nil {
		return nil, appErr
	}
	m, appErr := s.merchantRow(ctx, access.MerchantID)
	if appErr != nil {
		return nil, appErr
	}
	now := s.now()
	draft := in.Draft != nil && *in.Draft
	reviewStatus := ContentReviewDraft
	var publishedAt *time.Time
	if !draft {
		if appErr := s.checkFeature(ctx, merchantScope(m), featureflag.ContentPublish); appErr != nil {
			return nil, appErr
		}
		if s.featureEnabled(ctx, merchantScope(m), featureflag.ModerationAutoApprove) {
			reviewStatus = ContentReviewApproved
			t := now
			publishedAt = &t
		} else {
			reviewStatus = ContentReviewPending
		}
	}
	cityID := m.CityID
	row := &ContentPostRow{
		ID: newID(), MerchantID: access.MerchantID, CityID: &cityID, AuthorID: actor.UserID,
		Type: typ, Title: title, Body: body,
		MediaIDsJSON: marshalJSON(nonNilStrings(in.MediaURLs)), TagsJSON: marshalJSON(nonNilStrings(in.Tags)),
		ReviewStatus: reviewStatus, Context: ContentContextMerchantFeed,
		PublishedAt: publishedAt, CreatedAt: now, UpdatedAt: now,
	}
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		if err := s.repo.CreateContent(ctx, row); err != nil {
			return err
		}
		ev := actor.event("merchant", access.MerchantID, "content.create", "content_post", row.ID, nil, map[string]any{
			"type": row.Type, "title": row.Title, "review_status": row.ReviewStatus, "author_id": actor.UserID,
		})
		return audit.Record(ctx, tx, ev)
	})
	if txErr != nil {
		return nil, apperr.From(txErr)
	}
	return row, nil
}

// UpdateContent 更新内容（如从草稿转为发布，按开关计算审核状态）。
func (s *Service) UpdateContent(ctx context.Context, actor Actor, access *user.MerchantAccess, contentID string, patch ContentPatch) (*ContentPostRow, *apperr.E) {
	if appErr := requireContentPermission(access); appErr != nil {
		return nil, appErr
	}
	row, err := s.repo.GetContentByID(ctx, contentID)
	if err != nil {
		return nil, dbErr(err)
	}
	if row == nil || row.DeletedAt != nil || row.MerchantID != access.MerchantID {
		return nil, apperr.NotFound("内容不存在")
	}
	m, appErr := s.merchantRow(ctx, access.MerchantID)
	if appErr != nil {
		return nil, appErr
	}
	if patch.Title != nil {
		row.Title = strings.TrimSpace(*patch.Title)
	}
	if patch.Type != nil {
		row.Type = strings.TrimSpace(*patch.Type)
	}
	if patch.BodySet {
		if patch.Body == nil || strings.TrimSpace(*patch.Body) == "" {
			row.Body = nil
		} else {
			b := *patch.Body
			row.Body = &b
		}
	}
	if patch.MediaURLs != nil {
		row.MediaIDsJSON = marshalJSON(nonNilStrings(*patch.MediaURLs))
	}
	if patch.Tags != nil {
		row.TagsJSON = marshalJSON(nonNilStrings(*patch.Tags))
	}
	if appErr := validateContentCommon(row.Title, row.Type, row.Body, parseStringArray(row.MediaIDsJSON), parseStringArray(row.TagsJSON)); appErr != nil {
		return nil, appErr
	}
	beforeReviewStatus, beforeTitle, beforeType := row.ReviewStatus, row.Title, row.Type
	now := s.now()
	if patch.Draft != nil {
		if *patch.Draft {
			row.ReviewStatus = ContentReviewDraft
			row.PublishedAt = nil
		} else if row.ReviewStatus != ContentReviewApproved {
			if appErr := s.checkFeature(ctx, merchantScope(m), featureflag.ContentPublish); appErr != nil {
				return nil, appErr
			}
			if s.featureEnabled(ctx, merchantScope(m), featureflag.ModerationAutoApprove) {
				row.ReviewStatus = ContentReviewApproved
				if row.PublishedAt == nil {
					t := now
					row.PublishedAt = &t
				}
			} else {
				row.ReviewStatus = ContentReviewPending
				row.PublishedAt = nil
			}
		}
	}
	row.UpdatedAt = now
	before := map[string]any{"title": beforeTitle, "type": beforeType, "review_status": beforeReviewStatus}
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		if err := s.repo.UpdateContent(ctx, row); err != nil {
			return err
		}
		ev := actor.event("merchant", access.MerchantID, "content.update", "content_post", row.ID, before, map[string]any{
			"title": row.Title, "type": row.Type, "review_status": row.ReviewStatus, "published_at": row.PublishedAt,
		})
		return audit.Record(ctx, tx, ev)
	})
	if txErr != nil {
		return nil, apperr.From(txErr)
	}
	return row, nil
}

// DeleteContent 软删除商户内容（幂等）。
func (s *Service) DeleteContent(ctx context.Context, actor Actor, access *user.MerchantAccess, contentID string) *apperr.E {
	if appErr := requireContentPermission(access); appErr != nil {
		return appErr
	}
	row, err := s.repo.GetContentByID(ctx, contentID)
	if err != nil {
		return dbErr(err)
	}
	if row == nil || row.MerchantID != access.MerchantID {
		return apperr.NotFound("内容不存在")
	}
	if row.DeletedAt != nil {
		return nil
	}
	now := s.now()
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		if err := s.repo.SoftDeleteContent(ctx, row.ID, now); err != nil {
			return err
		}
		ev := actor.event("merchant", access.MerchantID, "content.delete", "content_post", row.ID,
			map[string]any{"review_status": row.ReviewStatus}, map[string]any{"deleted_at": now})
		return audit.Record(ctx, tx, ev)
	})
	if txErr != nil {
		return apperr.From(txErr)
	}
	return nil
}

func validateContentTypeFilter(typ string) (string, *apperr.E) {
	typ = strings.TrimSpace(typ)
	if typ == "" {
		return "", nil
	}
	if !validContentType(typ) {
		return "", apperr.Validation("内容类型非法")
	}
	return typ, nil
}

func validateContentReviewStatusFilter(status string) (string, *apperr.E) {
	status = strings.TrimSpace(status)
	if status == "" {
		return "", nil
	}
	switch status {
	case ContentReviewDraft, ContentReviewPending, ContentReviewApproved, ContentReviewRejected, ContentReviewHidden:
		return status, nil
	default:
		return "", apperr.Validation("review_status 非法")
	}
}

// ListMerchantContents 商户内容列表（全部审核状态，排除软删除）。
func (s *Service) ListMerchantContents(ctx context.Context, access *user.MerchantAccess, typ, reviewStatus string, page Page) ([]ContentPostRow, int64, *apperr.E) {
	if access == nil || access.MerchantID == "" {
		return nil, 0, apperr.Forbidden("没有操作权限")
	}
	typ, appErr := validateContentTypeFilter(typ)
	if appErr != nil {
		return nil, 0, appErr
	}
	rs, appErr := validateContentReviewStatusFilter(reviewStatus)
	if appErr != nil {
		return nil, 0, appErr
	}
	f := ContentFilter{MerchantID: access.MerchantID, Type: typ, ExcludeDeleted: true}
	if rs != "" {
		f.ReviewStatuses = []string{rs}
	}
	rows, total, err := s.repo.ListContents(ctx, f, page.Offset(), page.Limit())
	if err != nil {
		return nil, 0, dbErr(err)
	}
	return rows, total, nil
}

// ListPublicContents 公开内容列表（仅 approved 且未删除）。
func (s *Service) ListPublicContents(ctx context.Context, merchantID, typ string, page Page) ([]ContentPostRow, int64, *apperr.E) {
	typ, appErr := validateContentTypeFilter(typ)
	if appErr != nil {
		return nil, 0, appErr
	}
	f := ContentFilter{MerchantID: strings.TrimSpace(merchantID), Type: typ, PublicOnly: true}
	rows, total, err := s.repo.ListContents(ctx, f, page.Offset(), page.Limit())
	if err != nil {
		return nil, 0, dbErr(err)
	}
	return rows, total, nil
}

// ListAdminContents 平台内容审核列表。
func (s *Service) ListAdminContents(ctx context.Context, actor Actor, reviewStatus string, page Page) ([]ContentPostRow, int64, *apperr.E) {
	if appErr := s.requireAdmin(ctx, actor.UserID); appErr != nil {
		return nil, 0, appErr
	}
	rs, appErr := validateContentReviewStatusFilter(reviewStatus)
	if appErr != nil {
		return nil, 0, appErr
	}
	f := ContentFilter{ExcludeDeleted: true}
	if rs != "" {
		f.ReviewStatuses = []string{rs}
	}
	rows, total, err := s.repo.ListContents(ctx, f, page.Offset(), page.Limit())
	if err != nil {
		return nil, 0, dbErr(err)
	}
	return rows, total, nil
}

// ReviewAdminContent 平台审核内容（approve/restore→approved，hide/uphold→hidden，reject/reject_content→rejected）。
func (s *Service) ReviewAdminContent(ctx context.Context, actor Actor, contentID, resolution, note string) (*ContentPostRow, *apperr.E) {
	if appErr := s.requireAdmin(ctx, actor.UserID); appErr != nil {
		return nil, appErr
	}
	newStatus, outcome, ok := normalizeContentReviewResolution(resolution)
	if !ok {
		return nil, apperr.Validation("审核结论非法")
	}
	row, err := s.repo.GetContentByID(ctx, contentID)
	if err != nil {
		return nil, dbErr(err)
	}
	if row == nil {
		return nil, apperr.NotFound("内容不存在")
	}
	noteText := strings.TrimSpace(note)
	if noteText == "" {
		noteText = "内容审核：" + strings.TrimSpace(resolution)
	}
	noteText = truncateStr(noteText, 1000)
	now := s.now()
	beforeStatus := row.ReviewStatus
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		row.ReviewStatus = newStatus
		if newStatus == ContentReviewApproved {
			if row.PublishedAt == nil {
				row.PublishedAt = &now
			}
			row.DeletedAt = nil
		}
		row.UpdatedAt = now
		if err := s.repo.UpdateContent(ctx, row); err != nil {
			return err
		}
		caseRow := &ModerationCaseRow{
			ID: newID(), TargetType: ModerationTargetContentPost, TargetID: row.ID,
			MerchantID: &row.MerchantID, CityID: row.CityID, Source: ModerationSourceModeration,
			Status: outcome.DBStatus, Resolution: strCopy(outcome.Resolution),
			HandlingNote: &noteText, HandledBy: strCopy(actor.UserID),
			CreatedAt: now, ResolvedAt: &now, UpdatedAt: now,
		}
		if err := s.repo.CreateModerationCase(ctx, caseRow); err != nil {
			return err
		}
		ev := actor.event("merchant", row.MerchantID, "content.review", "content_post", row.ID,
			map[string]any{"review_status": beforeStatus},
			map[string]any{"review_status": newStatus, "resolution": outcome.Resolution, "note": noteText, "moderation_case_id": caseRow.ID})
		if err := audit.Record(ctx, tx, ev); err != nil {
			return err
		}
		ev2 := actor.event("merchant", row.MerchantID, "moderation.case.resolve", "moderation_case", caseRow.ID, nil, map[string]any{
			"status": outcome.DBStatus, "resolution": outcome.Resolution, "handling_note": noteText,
			"handled_by": actor.UserID, "target_type": ModerationTargetContentPost, "target_id": row.ID,
		})
		return audit.Record(ctx, tx, ev2)
	})
	if txErr != nil {
		return nil, apperr.From(txErr)
	}
	return row, nil
}

// StatsForContents 批量计算内容统计（点赞来自 like_count；分享/浏览来自 share_event）。
func (s *Service) StatsForContents(ctx context.Context, rows []ContentPostRow) (map[string]ContentStats, *apperr.E) {
	out := map[string]ContentStats{}
	if len(rows) == 0 {
		return out, nil
	}
	ids := make([]string, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
		out[r.ID] = ContentStats{Likes: r.LikeCount}
	}
	shares, err := s.repo.CountShareEventsByTarget(ctx, ModerationTargetContentPost, ids, []string{ShareEventShareCreate, ShareEventConvert})
	if err != nil {
		return nil, dbErr(err)
	}
	views, err := s.repo.CountShareEventsByTarget(ctx, ModerationTargetContentPost, ids, []string{ShareEventCardView, ShareEventLanding})
	if err != nil {
		return nil, dbErr(err)
	}
	for _, r := range rows {
		st := out[r.ID]
		st.Shares = shares[r.ID]
		st.Views = views[r.ID]
		out[r.ID] = st
	}
	return out, nil
}
