package ai

import (
	"bytes"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
)

// Handler 是 AI 域的 HTTP 处理器集合，由 internal/app 组合到 ServerInterface。
type Handler struct {
	svc *Service
}

// NewHandler 构造 AI 域 HTTP 处理器。
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// Service 返回底层服务（供测试/装配使用）。
func (h *Handler) Service() *Service { return h.svc }

func requireAISession(c *gin.Context) (*httpapi.Session, *apperr.E) {
	sess, ok := httpapi.SessionFrom(c)
	if !ok || sess == nil || sess.UserID == "" {
		return nil, apperr.Unauthenticated("缺少认证令牌")
	}
	return sess, nil
}

func actorFromSession(c *gin.Context, sess *httpapi.Session) Actor {
	role := ""
	if sess != nil && len(sess.Roles) > 0 {
		role = sess.Roles[0]
	}
	userID := ""
	if sess != nil {
		userID = sess.UserID
	}
	return Actor{
		UserID:    userID,
		Role:      role,
		RequestID: httpapi.RequestIDFrom(c),
		IP:        c.ClientIP(),
	}
}

func derefString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func bindOptionalObject(c *gin.Context) (*httpapi.ObjectBody, *apperr.E) {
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

// PostAiAdvice 受理 AI 建议生成任务，返回 202 与 job_id。
func (h *Handler) PostAiAdvice(c *gin.Context) {
	sess, appErr := requireAISession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.AiAdviceRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	in := CreateAdviceInput{
		AssistantType: string(req.AssistantType),
		TaskType:      req.TaskType,
		ScopeType:     string(req.ScopeType),
		ScopeID:       req.ScopeId,
	}
	if req.InputRefs != nil {
		in.InputRefs = *req.InputRefs
	}
	if req.Constraints != nil {
		in.Constraints = *req.Constraints
	}
	jobID, status, appErr := h.svc.CreateAdvice(c.Request.Context(), actorFromSession(c, sess), in, httpapi.IdempotencyKeyFrom(c))
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	c.JSON(http.StatusAccepted, httpapi.AcceptedResponse{
		JobId:  jobID,
		Status: httpapi.AcceptedResponseStatus(status),
	})
}

// GetAiAdvice 返回 AI 建议分页列表。
func (h *Handler) GetAiAdvice(c *gin.Context, params httpapi.GetAiAdviceParams) {
	sess, appErr := requireAISession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	filter := ListAdviceFilter{
		ScopeType:     derefString(params.ScopeType),
		ScopeID:       derefString(params.ScopeId),
		AssistantType: derefString(params.AssistantType),
		Status:        derefString(params.Status),
	}
	items, total, appErr := h.svc.ListAdvice(c.Request.Context(), actorFromSession(c, sess), filter, page)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	c.JSON(http.StatusOK, httpapi.NewPageResponse(items, page, int(total)))
}

// GetAiAdviceDetail 返回 AI 建议详情（也可用 job_id 查询尚未完成的生成任务状态）。
func (h *Handler) GetAiAdviceDetail(c *gin.Context, id string) {
	sess, appErr := requireAISession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	dto, appErr := h.svc.GetAdvice(c.Request.Context(), actorFromSession(c, sess), id)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	c.JSON(http.StatusOK, dto)
}

// PostAiAdviceApprove 人工审批通过 AI 建议。
func (h *Handler) PostAiAdviceApprove(c *gin.Context, id string) {
	sess, appErr := requireAISession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	note := ""
	body, appErr := bindOptionalObject(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if body != nil && body.Has("note") {
		v, _, verr := body.Str("note")
		if verr != nil {
			httpapi.WriteError(c, verr)
			return
		}
		if v != nil {
			note = *v
		}
	}
	dto, appErr := h.svc.ApproveAdvice(c.Request.Context(), actorFromSession(c, sess), id, note)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	c.JSON(http.StatusOK, dto)
}

// PostAiAdviceReject 人工拒绝 AI 建议（必须填写拒绝原因）。
func (h *Handler) PostAiAdviceReject(c *gin.Context, id string) {
	sess, appErr := requireAISession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.ReasonRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	dto, appErr := h.svc.RejectAdvice(c.Request.Context(), actorFromSession(c, sess), id, req.Reason)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	c.JSON(http.StatusOK, dto)
}

// PostAiAdviceFeedback 提交人工反馈。
func (h *Handler) PostAiAdviceFeedback(c *gin.Context, id string) {
	sess, appErr := requireAISession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	body, appErr := httpapi.BindObjectBody(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	adoptedPtr, present, appErr := body.Bool("adopted")
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if !present || adoptedPtr == nil {
		httpapi.WriteError(c, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: "adopted", Message: "必须为布尔值"}))
		return
	}
	in := FeedbackInput{Adopted: *adoptedPtr}
	if body.Has("effect_note") {
		v, _, verr := body.Str("effect_note")
		if verr != nil {
			httpapi.WriteError(c, verr)
			return
		}
		if v != nil {
			in.EffectNote = *v
		}
	}
	if body.Has("rating") {
		raw, ok := body.Raw("rating")
		if !ok || string(bytes.TrimSpace(raw)) == "null" {
			// 显式 null 视为未提供
		} else {
			fv, _, verr := body.Float("rating")
			if verr != nil {
				httpapi.WriteError(c, verr)
				return
			}
			if fv != nil {
				if *fv != float64(int(*fv)) {
					httpapi.WriteError(c, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: "rating", Message: "必须为 1-5 的整数"}))
					return
				}
				in.Rating = int(*fv)
			}
		}
	}
	dto, appErr := h.svc.FeedbackAdvice(c.Request.Context(), actorFromSession(c, sess), id, in)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	c.JSON(http.StatusOK, dto)
}

// GetAiStatus 返回 AI 能力状态（模型配置、降级与助手开关）。
func (h *Handler) GetAiStatus(c *gin.Context) {
	if _, appErr := requireAISession(c); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	status := h.svc.Status(c.Request.Context())
	c.JSON(http.StatusOK, status)
}

// GetKnowledgeEntries 返回已发布知识条目（需登录）。
func (h *Handler) GetKnowledgeEntries(c *gin.Context, params httpapi.GetKnowledgeEntriesParams) {
	sess, appErr := requireAISession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	items, total, appErr := h.svc.ListPublicKnowledge(c.Request.Context(), actorFromSession(c, sess), derefString(params.Category), page)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	c.JSON(http.StatusOK, httpapi.NewPageResponse(items, page, int(total)))
}

// GetAdminKnowledgeEntries 管理端知识条目列表。
func (h *Handler) GetAdminKnowledgeEntries(c *gin.Context, params httpapi.GetAdminKnowledgeEntriesParams) {
	sess, appErr := requireAISession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	items, total, appErr := h.svc.AdminListKnowledge(c.Request.Context(), actorFromSession(c, sess), derefString(params.Status), "", page)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	c.JSON(http.StatusOK, httpapi.NewPageResponse(items, page, int(total)))
}

// PostAdminKnowledgeEntries 新建知识条目。
func (h *Handler) PostAdminKnowledgeEntries(c *gin.Context) {
	sess, appErr := requireAISession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.KnowledgeEntryRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	in := CreateKnowledgeInput{
		Category: req.Category,
		Title:    req.Title,
		Content:  req.Content,
	}
	if req.Tags != nil {
		in.Tags = *req.Tags
	}
	dto, appErr := h.svc.CreateKnowledge(c.Request.Context(), actorFromSession(c, sess), in)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	c.JSON(http.StatusCreated, dto)
}

// PostAdminKnowledgeEntryReview 审核知识条目。
func (h *Handler) PostAdminKnowledgeEntryReview(c *gin.Context, id string) {
	sess, appErr := requireAISession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.ModerationResolveRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	note := ""
	if req.Note != nil {
		note = *req.Note
	}
	dto, appErr := h.svc.ReviewKnowledge(c.Request.Context(), actorFromSession(c, sess), strings.TrimSpace(id), ReviewKnowledgeInput{
		Resolution: string(req.Resolution),
		Note:       note,
	})
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	c.JSON(http.StatusOK, dto)
}

// PostAdminKnowledgeEntryPublish 发布知识条目。
func (h *Handler) PostAdminKnowledgeEntryPublish(c *gin.Context, id string) {
	sess, appErr := requireAISession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	dto, appErr := h.svc.PublishKnowledge(c.Request.Context(), actorFromSession(c, sess), strings.TrimSpace(id))
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	c.JSON(http.StatusOK, dto)
}

// PostAdminKnowledgeEntryArchive 归档知识条目。
func (h *Handler) PostAdminKnowledgeEntryArchive(c *gin.Context, id string) {
	sess, appErr := requireAISession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	dto, appErr := h.svc.ArchiveKnowledge(c.Request.Context(), actorFromSession(c, sess), strings.TrimSpace(id))
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	c.JSON(http.StatusOK, dto)
}
