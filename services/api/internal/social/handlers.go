package social

import (
	"bytes"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/user"
)

// Handler 是内容与社交域的 HTTP 处理器集合（由 internal/app 组合到 ServerInterface）。
type Handler struct {
	svc *Service
}

// NewHandler 构造处理器。
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func requireSession(c *gin.Context) (*httpapi.Session, *apperr.E) {
	sess, ok := httpapi.SessionFrom(c)
	if !ok || sess == nil || sess.UserID == "" {
		return nil, apperr.Unauthenticated("缺少认证令牌")
	}
	return sess, nil
}

func actorFrom(c *gin.Context, sess *httpapi.Session, role string) Actor {
	if role == "" {
		if sess != nil && len(sess.Roles) > 0 {
			role = sess.Roles[0]
		} else {
			role = user.RoleCustomer
		}
	}
	id := ""
	if sess != nil {
		id = sess.UserID
	}
	return Actor{UserID: id, Role: role, RequestID: httpapi.RequestIDFrom(c), IP: c.ClientIP()}
}

func (h *Handler) requireMerchant(c *gin.Context) (*httpapi.Session, *user.MerchantAccess, *apperr.E) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		return nil, nil, appErr
	}
	access, appErr := h.svc.resolveMerchantAccess(c.Request.Context(), sess.UserID)
	if appErr != nil {
		return nil, nil, appErr
	}
	return sess, access, nil
}

func (h *Handler) merchantActor(c *gin.Context, sess *httpapi.Session, access *user.MerchantAccess) Actor {
	role := ""
	if access != nil {
		role = access.Role
	}
	return actorFrom(c, sess, role)
}

func toSvcPage(p httpapi.Page) Page {
	return Page{Page: p.Page, PageSize: p.PageSize}
}

func ptrStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func ptrSlice(p *[]string) []string {
	if p == nil {
		return nil
	}
	return *p
}

func writeJSON(c *gin.Context, status int, body any) {
	c.JSON(status, body)
}

func writePage[T any](c *gin.Context, items []T, p httpapi.Page, total int64) {
	writeJSON(c, http.StatusOK, httpapi.NewPageResponse(items, p, int(total)))
}

// optionalBody 读取可选 JSON 对象请求体（空体返回 nil）。
func optionalBody(c *gin.Context) (*httpapi.ObjectBody, *apperr.E) {
	if c.Request == nil || c.Request.Body == nil {
		return nil, nil
	}
	raw, err := io.ReadAll(c.Request.Body)
	if err != nil {
		return nil, apperr.Validation("请求体读取失败")
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(raw))
	return httpapi.BindObjectBody(c)
}

func optionalNote(c *gin.Context) (string, *apperr.E) {
	obj, appErr := optionalBody(c)
	if appErr != nil || obj == nil {
		return "", appErr
	}
	v, present, appErr := obj.Str("note")
	if appErr != nil {
		return "", appErr
	}
	if present && v != nil {
		return strings.TrimSpace(*v), nil
	}
	return "", nil
}

func parseContentPatch(c *gin.Context) (ContentPatch, *apperr.E) {
	var patch ContentPatch
	obj, appErr := optionalBody(c)
	if appErr != nil || obj == nil {
		return patch, appErr
	}
	if v, present, e := obj.Str("title"); e != nil {
		return patch, e
	} else if present {
		if v == nil {
			return patch, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: "title", Message: "必须为字符串"})
		}
		patch.Title = v
	}
	if v, present, e := obj.Str("type"); e != nil {
		return patch, e
	} else if present {
		if v == nil {
			return patch, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: "type", Message: "必须为字符串"})
		}
		patch.Type = v
	}
	if v, present, e := obj.Str("body"); e != nil {
		return patch, e
	} else if present {
		patch.BodySet = true
		patch.Body = v
	}
	if v, present, e := obj.StrSlice("media_urls"); e != nil {
		return patch, e
	} else if present {
		vv := v
		patch.MediaURLs = &vv
	}
	if v, present, e := obj.StrSlice("tags"); e != nil {
		return patch, e
	} else if present {
		vv := v
		patch.Tags = &vv
	}
	if v, present, e := obj.Bool("draft"); e != nil {
		return patch, e
	} else if present && v != nil {
		patch.Draft = v
	}
	return patch, nil
}

func contentDTOList(rows []ContentPostRow, stats map[string]ContentStats) []httpapi.ContentPost {
	out := make([]httpapi.ContentPost, 0, len(rows))
	for i := range rows {
		r := rows[i]
		out = append(out, toContentDTO(&r, stats[r.ID]))
	}
	return out
}

func ideaDTOList(metas []IdeaWithMeta) []httpapi.CoCreationIdea {
	out := make([]httpapi.CoCreationIdea, 0, len(metas))
	for _, m := range metas {
		out = append(out, toIdeaDTO(m))
	}
	return out
}

func reviewDTOList(rows []ReviewRow) []httpapi.Review {
	out := make([]httpapi.Review, 0, len(rows))
	for i := range rows {
		r := rows[i]
		out = append(out, toReviewDTO(&r))
	}
	return out
}

func moderationDTOList(rows []ModerationCaseRow) []httpapi.ModerationCase {
	out := make([]httpapi.ModerationCase, 0, len(rows))
	for i := range rows {
		r := rows[i]
		out = append(out, toModerationDTO(&r))
	}
	return out
}

func optionalUserID(c *gin.Context) string {
	if sess, ok := httpapi.OptionalSession(c); ok && sess != nil {
		return sess.UserID
	}
	return ""
}

// ---- 内容（公开 / 商户 / 平台） ----

// GetPublicMerchantContents 公开商户内容列表（GET /v1/merchants/{id}/contents）。
func (h *Handler) GetPublicMerchantContents(c *gin.Context, id string, params httpapi.GetPublicMerchantContentsParams) {
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if _, appErr := h.svc.merchantRow(c.Request.Context(), id); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	rows, total, appErr := h.svc.ListPublicContents(c.Request.Context(), id, ptrStr(params.Type), toSvcPage(page))
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	stats, appErr := h.svc.StatsForContents(c.Request.Context(), rows)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writePage(c, contentDTOList(rows, stats), page, total)
}

// GetContent 公开内容列表（GET /v1/content）。
func (h *Handler) GetContent(c *gin.Context, params httpapi.GetContentParams) {
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	rows, total, appErr := h.svc.ListPublicContents(c.Request.Context(), ptrStr(params.MerchantId), ptrStr(params.Type), toSvcPage(page))
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	stats, appErr := h.svc.StatsForContents(c.Request.Context(), rows)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writePage(c, contentDTOList(rows, stats), page, total)
}

// PostContent 创建内容（POST /v1/content；商户员工/授权作者）。
func (h *Handler) PostContent(c *gin.Context) {
	sess, access, appErr := h.requireMerchant(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.ContentUpsertRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	row, appErr := h.svc.CreateContent(c.Request.Context(), h.merchantActor(c, sess, access), access, ContentInput{
		Title: req.Title, Type: string(req.Type), Body: req.Body, MediaURLs: ptrSlice(req.MediaUrls), Tags: ptrSlice(req.Tags), Draft: req.Draft,
	})
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	stats, appErr := h.svc.StatsForContents(c.Request.Context(), []ContentPostRow{*row})
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusCreated, toContentDTO(row, stats[row.ID]))
}

// PatchContent 更新内容（PATCH /v1/content/{id}）。
func (h *Handler) PatchContent(c *gin.Context, id string) {
	sess, access, appErr := h.requireMerchant(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	patch, appErr := parseContentPatch(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	row, appErr := h.svc.UpdateContent(c.Request.Context(), h.merchantActor(c, sess, access), access, id, patch)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	stats, appErr := h.svc.StatsForContents(c.Request.Context(), []ContentPostRow{*row})
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusOK, toContentDTO(row, stats[row.ID]))
}

// PostContentReactions 对内容点赞/有用（POST /v1/content/{id}/reactions）。
func (h *Handler) PostContentReactions(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.ReactionRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	res, appErr := h.svc.ReactContent(c.Request.Context(), actorFrom(c, sess, ""), id, string(req.Type))
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusOK, httpapi.ReactionResult{
		Count: res.Count, Reacted: res.Reacted, TargetId: res.TargetID, Type: res.Type,
	})
}

// DeleteContentReactions 取消对内容的反应（DELETE /v1/content/{id}/reactions）。
func (h *Handler) DeleteContentReactions(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if appErr := h.svc.UnreactContent(c.Request.Context(), actorFrom(c, sess, ""), id); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	c.Status(http.StatusNoContent)
}

// GetMerchantContents 商户内容列表（GET /v1/merchant/contents）。
func (h *Handler) GetMerchantContents(c *gin.Context, params httpapi.GetMerchantContentsParams) {
	sess, access, appErr := h.requireMerchant(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	_ = sess
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	rows, total, appErr := h.svc.ListMerchantContents(c.Request.Context(), access, ptrStr(params.Type), ptrStr(params.ReviewStatus), toSvcPage(page))
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	stats, appErr := h.svc.StatsForContents(c.Request.Context(), rows)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writePage(c, contentDTOList(rows, stats), page, total)
}

// PostMerchantContents 商户创建内容（POST /v1/merchant/contents）。
func (h *Handler) PostMerchantContents(c *gin.Context) {
	sess, access, appErr := h.requireMerchant(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.ContentUpsertRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	row, appErr := h.svc.CreateContent(c.Request.Context(), h.merchantActor(c, sess, access), access, ContentInput{
		Title: req.Title, Type: string(req.Type), Body: req.Body, MediaURLs: ptrSlice(req.MediaUrls), Tags: ptrSlice(req.Tags), Draft: req.Draft,
	})
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	stats, appErr := h.svc.StatsForContents(c.Request.Context(), []ContentPostRow{*row})
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusCreated, toContentDTO(row, stats[row.ID]))
}

// PatchMerchantContent 商户更新内容（PATCH /v1/merchant/contents/{id}）。
func (h *Handler) PatchMerchantContent(c *gin.Context, id string) {
	sess, access, appErr := h.requireMerchant(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	patch, appErr := parseContentPatch(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	row, appErr := h.svc.UpdateContent(c.Request.Context(), h.merchantActor(c, sess, access), access, id, patch)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	stats, appErr := h.svc.StatsForContents(c.Request.Context(), []ContentPostRow{*row})
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusOK, toContentDTO(row, stats[row.ID]))
}

// DeleteMerchantContent 商户删除内容（DELETE /v1/merchant/contents/{id}，软删除 204）。
func (h *Handler) DeleteMerchantContent(c *gin.Context, id string) {
	sess, access, appErr := h.requireMerchant(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if appErr := h.svc.DeleteContent(c.Request.Context(), h.merchantActor(c, sess, access), access, id); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	c.Status(http.StatusNoContent)
}

// PostMerchantContentPostReviewReply 回复内容下的评价（POST /v1/merchant/content-posts/{id}/reviews/{reviewId}/reply）。
func (h *Handler) PostMerchantContentPostReviewReply(c *gin.Context, id string, reviewId string) {
	sess, access, appErr := h.requireMerchant(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.ReplyRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	row, appErr := h.svc.ReplyContentPostReview(c.Request.Context(), h.merchantActor(c, sess, access), access, id, reviewId, req.Content)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusOK, toReviewDTO(row))
}

// ---- 媒体 ----

// PostMerchantMediaUploadUrl 申请媒体上传预签名地址（POST /v1/merchant/media/upload-url）。
func (h *Handler) PostMerchantMediaUploadUrl(c *gin.Context) {
	sess, access, appErr := h.requireMerchant(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.MediaUploadUrlRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	row, presign, appErr := h.svc.UploadMediaURL(c.Request.Context(), h.merchantActor(c, sess, access), access, MediaUploadInput{
		Filename: ptrStr(req.Filename), MediaType: string(req.MediaType), MimeType: req.MimeType, SizeBytes: int64(req.SizeBytes),
	})
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	method := httpapi.PUT
	if strings.EqualFold(presign.Method, "POST") {
		method = httpapi.POST
	}
	writeJSON(c, http.StatusOK, httpapi.MediaUploadUrlResponse{
		MediaId: row.ID, UploadUrl: presign.UploadURL, Method: method,
		Headers: presign.Headers, ExpiresAt: presign.ExpiresAt,
	})
}

// PostMerchantMediaComplete 媒体上传完成确认（POST /v1/merchant/media/{id}/complete）。
func (h *Handler) PostMerchantMediaComplete(c *gin.Context, id string) {
	sess, access, appErr := h.requireMerchant(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	sha256Declared := strings.TrimSpace(c.Query("sha256"))
	if obj, appErr := optionalBody(c); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	} else if obj != nil {
		if v, present, e := obj.Str("sha256"); e != nil {
			httpapi.WriteError(c, e)
			return
		} else if present && v != nil {
			sha256Declared = strings.TrimSpace(*v)
		}
	}
	row, appErr := h.svc.CompleteMedia(c.Request.Context(), h.merchantActor(c, sess, access), access, id, sha256Declared)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusOK, toMediaDTO(row, h.svc.store.PublicURL(row.StorageKey)))
}

// ---- 评价（商户） ----

// GetMerchantReviews 商户评价列表（GET /v1/merchant/reviews）。
func (h *Handler) GetMerchantReviews(c *gin.Context, params httpapi.GetMerchantReviewsParams) {
	_, access, appErr := h.requireMerchant(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	rows, total, appErr := h.svc.ListMerchantReviews(c.Request.Context(), access, toSvcPage(page))
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writePage(c, reviewDTOList(rows), page, total)
}

// PostMerchantReviewReply 回复评价（POST /v1/merchant/reviews/{id}/reply）。
func (h *Handler) PostMerchantReviewReply(c *gin.Context, id string) {
	sess, access, appErr := h.requireMerchant(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.ReplyRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	row, appErr := h.svc.ReplyReview(c.Request.Context(), h.merchantActor(c, sess, access), access, id, req.Content)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusOK, toReviewDTO(row))
}

// PostMerchantReviewReport 商户举报评价（POST /v1/merchant/reviews/{id}/report）。
func (h *Handler) PostMerchantReviewReport(c *gin.Context, id string) {
	sess, access, appErr := h.requireMerchant(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.ReportRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	row, appErr := h.svc.ReportReview(c.Request.Context(), h.merchantActor(c, sess, access), access, id, ReportInput{
		TargetType: string(req.TargetType), TargetID: req.TargetId,
		Reason: req.Reason, Detail: ptrStr(req.Detail), EvidenceURLs: ptrSlice(req.EvidenceUrls),
	})
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusOK, toModerationDTO(row))
}

// ---- 评价（顾客） ----

// PostBookingReview 提交评价（POST /v1/bookings/{id}/review；仅本人已核销订单）。
func (h *Handler) PostBookingReview(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.CreateReviewRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	row, appErr := h.svc.CreateReview(c.Request.Context(), actorFrom(c, sess, user.RoleCustomer), id, ReviewInput{
		Rating: req.Rating, Content: req.Content, Images: ptrSlice(req.Images),
	})
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusCreated, toReviewDTO(row))
}

// PostReviewReactions 对评价点赞/有用（POST /v1/reviews/{id}/reactions）。
func (h *Handler) PostReviewReactions(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.ReactionRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	res, appErr := h.svc.ReactReview(c.Request.Context(), actorFrom(c, sess, ""), id, string(req.Type))
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusOK, httpapi.ReactionResult{
		Count: res.Count, Reacted: res.Reacted, TargetId: res.TargetID, Type: res.Type,
	})
}

// ---- 共创 ----

// GetIdeas 公开共创提议列表（GET /v1/ideas）。
func (h *Handler) GetIdeas(c *gin.Context, params httpapi.GetIdeasParams) {
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	metas, total, appErr := h.svc.ListIdeas(c.Request.Context(), optionalUserID(c), ptrStr(params.MerchantId), ptrStr(params.Status), toSvcPage(page))
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writePage(c, ideaDTOList(metas), page, total)
}

// PostIdeas 提交共创提议（POST /v1/ideas）。
func (h *Handler) PostIdeas(c *gin.Context) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.IdeaCreateRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	meta, appErr := h.svc.CreateIdea(c.Request.Context(), actorFrom(c, sess, user.RoleCustomer), IdeaCreateInput{
		MerchantID: req.MerchantId, Title: req.Title, Description: req.Description,
	})
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusCreated, toIdeaDTO(*meta))
}

// GetIdea 提议详情（GET /v1/ideas/{id}）。
func (h *Handler) GetIdea(c *gin.Context, id string) {
	meta, appErr := h.svc.GetIdea(c.Request.Context(), optionalUserID(c), id)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusOK, toIdeaDTO(*meta))
}

// PostIdeaVotes 投票（POST /v1/ideas/{id}/votes）。
func (h *Handler) PostIdeaVotes(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	meta, appErr := h.svc.VoteIdea(c.Request.Context(), actorFrom(c, sess, ""), id)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusOK, toIdeaDTO(*meta))
}

// DeleteIdeaVotes 取消投票（DELETE /v1/ideas/{id}/votes）。
func (h *Handler) DeleteIdeaVotes(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if appErr := h.svc.UnvoteIdea(c.Request.Context(), actorFrom(c, sess, ""), id); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	c.Status(http.StatusNoContent)
}

// PostIdeaComments 评论提议（POST /v1/ideas/{id}/comments）。
func (h *Handler) PostIdeaComments(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.CommentRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	row, appErr := h.svc.CommentIdea(c.Request.Context(), actorFrom(c, sess, ""), id, req.Content, req.ParentId)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusCreated, toIdeaCommentDTO(row))
}

// GetMerchantIdeas 商户共创提议列表（GET /v1/merchant/ideas）。
func (h *Handler) GetMerchantIdeas(c *gin.Context, params httpapi.GetMerchantIdeasParams) {
	_, access, appErr := h.requireMerchant(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	metas, total, appErr := h.svc.ListMerchantIdeas(c.Request.Context(), access, ptrStr(params.Status), toSvcPage(page))
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writePage(c, ideaDTOList(metas), page, total)
}

// PostMerchantIdeaReply 商户回复提议（POST /v1/merchant/ideas/{id}/reply）。
func (h *Handler) PostMerchantIdeaReply(c *gin.Context, id string) {
	sess, access, appErr := h.requireMerchant(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.ReplyRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	meta, appErr := h.svc.ReplyIdea(c.Request.Context(), h.merchantActor(c, sess, access), access, id, req.Content)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusOK, toIdeaDTO(*meta))
}

// PostMerchantIdeaAccept 采纳提议（POST /v1/merchant/ideas/{id}/accept）。
func (h *Handler) PostMerchantIdeaAccept(c *gin.Context, id string) {
	sess, access, appErr := h.requireMerchant(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	note, appErr := optionalNote(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	meta, appErr := h.svc.AcceptIdea(c.Request.Context(), h.merchantActor(c, sess, access), access, id, note)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusOK, toIdeaDTO(*meta))
}

// PostMerchantIdeaReject 拒绝提议（POST /v1/merchant/ideas/{id}/reject）。
func (h *Handler) PostMerchantIdeaReject(c *gin.Context, id string) {
	sess, access, appErr := h.requireMerchant(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	note, appErr := optionalNote(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	meta, appErr := h.svc.RejectIdea(c.Request.Context(), h.merchantActor(c, sess, access), access, id, note)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusOK, toIdeaDTO(*meta))
}

// PostMerchantIdeaTrial 标记试做（POST /v1/merchant/ideas/{id}/trial）。
func (h *Handler) PostMerchantIdeaTrial(c *gin.Context, id string) {
	sess, access, appErr := h.requireMerchant(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	note, appErr := optionalNote(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	meta, appErr := h.svc.TrialIdea(c.Request.Context(), h.merchantActor(c, sess, access), access, id, note)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusOK, toIdeaDTO(*meta))
}

// PostMerchantIdeaLaunch 上架并关联菜品（POST /v1/merchant/ideas/{id}/launch）。
func (h *Handler) PostMerchantIdeaLaunch(c *gin.Context, id string) {
	sess, access, appErr := h.requireMerchant(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.IdeaLaunchRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	meta, appErr := h.svc.LaunchIdea(c.Request.Context(), h.merchantActor(c, sess, access), access, id, IdeaLaunchInput{
		DishID: req.DishId, ConsentRecord: req.ConsentRecord, Note: req.Note,
	})
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusOK, toIdeaDTO(*meta))
}

// ---- 分享卡 ----

// PostMerchantShareCards 生成分享卡（POST /v1/merchant/share-cards）。
func (h *Handler) PostMerchantShareCards(c *gin.Context) { h.createShareCard(c) }

// PostShareCards 生成分享卡/海报素材（POST /v1/share-cards，通用入口，商户内容权限）。
func (h *Handler) PostShareCards(c *gin.Context) { h.createShareCard(c) }

func (h *Handler) createShareCard(c *gin.Context) {
	sess, access, appErr := h.requireMerchant(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.ShareCardRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	data, appErr := h.svc.CreateShareCard(c.Request.Context(), h.merchantActor(c, sess, access), access, ShareCardInput{
		MerchantID: req.MerchantId, SessionID: ptrStr(req.SessionId), ContentID: ptrStr(req.ContentId),
		DishID: ptrStr(req.DishId), Channel: ptrStr(req.Channel),
	})
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	expires := data.ExpiresAt
	img := data.ImageURL
	writeJSON(c, http.StatusCreated, httpapi.ShareCard{
		Token: data.Token, ExpiresAt: &expires, ImageUrl: &img, LandingUrl: data.LandingURL,
		MerchantId: data.MerchantID, SessionId: data.SessionID, DishId: data.DishID,
	})
}

// PostShareCardResolve 解析分享卡落地参数（POST /v1/share-cards/{token}/resolve，公开）。
func (h *Handler) PostShareCardResolve(c *gin.Context, token string) {
	// 公开接口：请求体可选，若提供必须是合法 JSON 对象。
	if _, appErr := optionalBody(c); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	data := h.svc.ResolveShareToken(c.Request.Context(), token)
	resp := httpapi.ShareCardResolveResponse{Valid: data.Valid}
	if data.Valid {
		mid, sid, cid := data.MerchantID, data.SessionID, data.ContentID
		resp.MerchantId = &mid
		if sid != "" {
			resp.SessionId = &sid
		}
		if cid != "" {
			resp.ContentId = &cid
		}
		attr := data.Attribution
		resp.Attribution = &attr
	}
	writeJSON(c, http.StatusOK, resp)
}

// PostShareEvents 上报分享事件（POST /v1/share-events，公开；按 dedup_key 幂等）。
func (h *Handler) PostShareEvents(c *gin.Context) {
	var req httpapi.ShareEventRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var meta map[string]any
	if req.Metadata != nil {
		meta = *req.Metadata
	}
	row, appErr := h.svc.IngestShareEvent(c.Request.Context(), optionalUserID(c), ShareEventInput{
		Channel: string(req.Channel), EventType: string(req.EventType),
		MerchantID: req.MerchantId, SessionID: req.SessionId, ShareCardToken: req.ShareCardToken,
		VisitorID: req.VisitorId, OccurredAt: req.OccurredAt, Metadata: meta,
	})
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusAccepted, httpapi.AcceptedResponse{
		JobId: row.ID, Status: httpapi.AcceptedResponseStatusAccepted,
	})
}

// ---- 审核 / 举报 / 申诉 ----

// PostModerationReports 提交举报（POST /v1/moderation/reports）。
func (h *Handler) PostModerationReports(c *gin.Context) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.ReportRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	row, appErr := h.svc.CreateReport(c.Request.Context(), actorFrom(c, sess, ""), ReportInput{
		TargetType: string(req.TargetType), TargetID: req.TargetId, Reason: req.Reason,
		Detail: ptrStr(req.Detail), EvidenceURLs: ptrSlice(req.EvidenceUrls),
	})
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusCreated, toModerationDTO(row))
}

// PostModerationCaseAppeal 发起申诉（POST /v1/moderation/cases/{id}/appeal）。
func (h *Handler) PostModerationCaseAppeal(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.AppealRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	row, appErr := h.svc.Appeal(c.Request.Context(), actorFrom(c, sess, ""), id, AppealInput{
		Reason: req.Reason, EvidenceURLs: ptrSlice(req.EvidenceUrls),
	})
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusCreated, toModerationDTO(row))
}

// GetModerationMine 我的举报/申诉工单（GET /v1/moderation/mine）。
func (h *Handler) GetModerationMine(c *gin.Context, params httpapi.GetModerationMineParams) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	rows, total, appErr := h.svc.ListMyModerationCases(c.Request.Context(), actorFrom(c, sess, ""), toSvcPage(page))
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writePage(c, moderationDTOList(rows), page, total)
}

// GetAdminModerationCases 审核工单列表（GET /v1/admin/moderation-cases）。
func (h *Handler) GetAdminModerationCases(c *gin.Context, params httpapi.GetAdminModerationCasesParams) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	rows, total, appErr := h.svc.ListAdminModerationCases(c.Request.Context(), actorFrom(c, sess, ""), ptrStr(params.Status), ptrStr(params.TargetType), toSvcPage(page))
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writePage(c, moderationDTOList(rows), page, total)
}

// PostAdminModerationCaseResolve 处理审核工单（POST /v1/admin/moderation-cases/{id}/resolve）。
func (h *Handler) PostAdminModerationCaseResolve(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.ModerationResolveRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	row, appErr := h.svc.ResolveModerationCase(c.Request.Context(), actorFrom(c, sess, ""), id, string(req.Resolution), ptrStr(req.Note))
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusOK, toModerationDTO(row))
}

// PostAdminModerationCaseAppealDecide 裁决申诉（POST /v1/admin/moderation-cases/{id}/appeals/decide）。
func (h *Handler) PostAdminModerationCaseAppealDecide(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	obj, appErr := optionalBody(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if obj == nil {
		httpapi.WriteError(c, httpapi.ValidationFailed("请求体不能为空"))
		return
	}
	decision := ""
	for _, key := range []string{"resolution", "decision", "result", "outcome", "action"} {
		v, present, e := obj.Str(key)
		if e != nil {
			httpapi.WriteError(c, e)
			return
		}
		if present && v != nil && strings.TrimSpace(*v) != "" {
			decision = strings.TrimSpace(*v)
			break
		}
	}
	if decision == "" {
		httpapi.WriteError(c, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: "resolution", Message: "必须提供裁决结论"}))
		return
	}
	note := ""
	for _, key := range []string{"note", "resolution_note", "comment", "reason"} {
		v, present, e := obj.Str(key)
		if e != nil {
			httpapi.WriteError(c, e)
			return
		}
		if present && v != nil && strings.TrimSpace(*v) != "" {
			note = strings.TrimSpace(*v)
			break
		}
	}
	row, appErr := h.svc.DecideAppeal(c.Request.Context(), actorFrom(c, sess, ""), id, decision, note)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusOK, toModerationDTO(row))
}

// GetAdminContents 平台内容审核列表（GET /v1/admin/contents）。
func (h *Handler) GetAdminContents(c *gin.Context, params httpapi.GetAdminContentsParams) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	rows, total, appErr := h.svc.ListAdminContents(c.Request.Context(), actorFrom(c, sess, ""), ptrStr(params.ReviewStatus), toSvcPage(page))
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	stats, appErr := h.svc.StatsForContents(c.Request.Context(), rows)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writePage(c, contentDTOList(rows, stats), page, total)
}

// PostAdminContentReview 平台审核内容（POST /v1/admin/contents/{id}/review）。
func (h *Handler) PostAdminContentReview(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.ModerationResolveRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	row, appErr := h.svc.ReviewAdminContent(c.Request.Context(), actorFrom(c, sess, ""), id, string(req.Resolution), ptrStr(req.Note))
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	stats, appErr := h.svc.StatsForContents(c.Request.Context(), []ContentPostRow{*row})
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusOK, toContentDTO(row, stats[row.ID]))
}
