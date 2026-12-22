package channel

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
)

// Handler 是渠道域 HTTP 处理器（由 internal/app 组合到 ServerInterface）。
type Handler struct {
	svc *Service
}

// NewHandler 构造渠道域处理器。
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func requireSession(c *gin.Context) (*httpapi.Session, *apperr.E) {
	sess, ok := httpapi.SessionFrom(c)
	if !ok || sess == nil || sess.UserID == "" {
		return nil, apperr.Unauthenticated("缺少认证令牌")
	}
	return sess, nil
}

func sessionRole(sess *httpapi.Session) string {
	if sess != nil && len(sess.Roles) > 0 {
		return sess.Roles[0]
	}
	return ""
}

func actorFrom(c *gin.Context, sess *httpapi.Session) Actor {
	id := ""
	role := ""
	if sess != nil {
		id = sess.UserID
		role = sessionRole(sess)
	}
	return Actor{UserID: id, Role: role, RequestID: httpapi.RequestIDFrom(c), IP: c.ClientIP()}
}

func (h *Handler) callerFrom(c *gin.Context, sess *httpapi.Session) (*Caller, *apperr.E) {
	return h.svc.ResolveCaller(c.Request.Context(), sess.UserID, sessionRole(sess))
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

func requiredBody(c *gin.Context) (*httpapi.ObjectBody, *apperr.E) {
	if c.Request == nil || c.Request.Body == nil {
		return nil, apperr.Validation("请求体不能为空")
	}
	return httpapi.BindObjectBody(c)
}

// ---- 敏感凭据防护 ----

// forbiddenPlaintextKeys 是禁止出现在请求体中的明文凭据字段（只允许 *ref 引用字段）。
var forbiddenPlaintextKeys = []string{
	"access_token", "refresh_token", "secret", "app_secret", "client_secret",
	"password", "credential", "openid", "open_id", "session_key", "private_key",
}

func rejectPlaintextCredentials(obj *httpapi.ObjectBody) *apperr.E {
	for _, key := range forbiddenPlaintextKeys {
		if obj.Has(key) {
			return apperr.Validation("禁止提交明文凭据，请使用凭据引用字段（access_token_ref/refresh_token_ref）")
		}
	}
	return nil
}

func objStringPtr(obj *httpapi.ObjectBody, key string) (*string, bool, *apperr.E) {
	v, present, appErr := obj.Str(key)
	if appErr != nil || !present {
		return nil, present, appErr
	}
	if v == nil {
		empty := ""
		return &empty, true, nil
	}
	return v, true, nil
}

// ---- 渠道能力矩阵（公开） ----

// GetChannels 返回渠道能力矩阵（GET /v1/channels，公开）。
func (h *Handler) GetChannels(c *gin.Context) {
	items, appErr := h.svc.ListChannels(c.Request.Context())
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusOK, items)
}

// ---- 渠道账号 ----

func parseAccountUpsert(c *gin.Context) (AccountUpsertInput, *apperr.E) {
	var in AccountUpsertInput
	obj, appErr := requiredBody(c)
	if appErr != nil {
		return in, appErr
	}
	if appErr := rejectPlaintextCredentials(obj); appErr != nil {
		return in, appErr
	}
	strField := func(key string, dst *string) *apperr.E {
		v, present, e := objStringPtr(obj, key)
		if e != nil {
			return e
		}
		if present && v != nil {
			*dst = *v
		}
		return nil
	}
	if err := strField("channel_code", &in.ChannelCode); err != nil {
		return in, err
	}
	if err := strField("display_name", &in.DisplayName); err != nil {
		return in, err
	}
	if err := strField("external_account_id", &in.ExternalAccountID); err != nil {
		return in, err
	}
	if err := strField("access_token_ref", &in.AccessTokenRef); err != nil {
		return in, err
	}
	if err := strField("refresh_token_ref", &in.RefreshTokenRef); err != nil {
		return in, err
	}
	if err := strField("owner_type", &in.OwnerType); err != nil {
		return in, err
	}
	if err := strField("owner_id", &in.OwnerID); err != nil {
		return in, err
	}
	expires, present, e := obj.Time("expires_at")
	if e != nil {
		return in, e
	}
	if present {
		in.ExpiresAt = expires
	}
	return in, nil
}

func parseAccountPatch(c *gin.Context) (AccountPatch, *apperr.E) {
	var p AccountPatch
	obj, appErr := requiredBody(c)
	if appErr != nil {
		return p, appErr
	}
	if appErr := rejectPlaintextCredentials(obj); appErr != nil {
		return p, appErr
	}
	if v, present, e := objStringPtr(obj, "display_name"); e != nil {
		return p, e
	} else if present {
		p.DisplayName = v
	}
	if v, present, e := objStringPtr(obj, "external_account_id"); e != nil {
		return p, e
	} else if present {
		p.ExternalAccountID = v
	}
	if v, present, e := objStringPtr(obj, "auth_status"); e != nil {
		return p, e
	} else if present {
		p.AuthStatus = v
	}
	if v, present, e := objStringPtr(obj, "status"); e != nil {
		return p, e
	} else if present {
		p.Status = v
	}
	if v, present, e := objStringPtr(obj, "access_token_ref"); e != nil {
		return p, e
	} else if present {
		p.AccessTokenRefSet = true
		p.AccessTokenRef = v
	}
	if v, present, e := objStringPtr(obj, "refresh_token_ref"); e != nil {
		return p, e
	} else if present {
		p.RefreshTokenRefSet = true
		p.RefreshTokenRef = v
	}
	if v, present, e := obj.Time("expires_at"); e != nil {
		return p, e
	} else if present {
		p.ExpiresAtSet = true
		p.ExpiresAt = v
	}
	return p, nil
}

// GetChannelAccounts 渠道账号列表（按授权范围，GET /v1/channel-accounts）。
func (h *Handler) GetChannelAccounts(c *gin.Context, params httpapi.GetChannelAccountsParams) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	caller, appErr := h.callerFrom(c, sess)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	rows, total, appErr := h.svc.ListAccounts(c.Request.Context(), caller, AccountListFilter{
		Page: toSvcPage(page), OwnerType: ptrStr(params.OwnerType), OwnerID: ptrStr(params.OwnerId),
	})
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writePage(c, channelAccountDTOList(rows), page, total)
}

// PostChannelAccounts 登记渠道账号（POST /v1/channel-accounts，归属按会话推断或显式指定）。
func (h *Handler) PostChannelAccounts(c *gin.Context) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	caller, appErr := h.callerFrom(c, sess)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	in, appErr := parseAccountUpsert(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	row, appErr := h.svc.CreateAccount(c.Request.Context(), caller, actorFrom(c, sess), in, "")
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusCreated, toChannelAccountDTO(row))
}

// PatchChannelAccount 更新账号显示名/状态（PATCH /v1/channel-accounts/{id}）。
func (h *Handler) PatchChannelAccount(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	caller, appErr := h.callerFrom(c, sess)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	patch, appErr := parseAccountPatch(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	row, appErr := h.svc.UpdateAccount(c.Request.Context(), caller, actorFrom(c, sess), id, patch)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusOK, toChannelAccountDTO(row))
}

// PostChannelAccountRevoke 撤回账号授权（POST /v1/channel-accounts/{id}/revoke）。
func (h *Handler) PostChannelAccountRevoke(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	caller, appErr := h.callerFrom(c, sess)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	row, appErr := h.svc.RevokeAccount(c.Request.Context(), caller, actorFrom(c, sess), id)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusOK, toChannelAccountDTO(row))
}

// GetMerchantChannelAccounts 商户渠道账号列表（GET /v1/merchant/channel-accounts）。
func (h *Handler) GetMerchantChannelAccounts(c *gin.Context) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	caller, appErr := h.callerFrom(c, sess)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if caller.Merchant == nil {
		httpapi.WriteError(c, apperr.Forbidden("没有操作权限"))
		return
	}
	page, appErr := httpapi.ParsePage(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	rows, total, appErr := h.svc.ListMerchantAccounts(c.Request.Context(), caller, toSvcPage(page))
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writePage(c, channelAccountDTOList(rows), page, total)
}

// PostMerchantChannelAccounts 商户登记本商户渠道账号（POST /v1/merchant/channel-accounts）。
func (h *Handler) PostMerchantChannelAccounts(c *gin.Context) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	caller, appErr := h.callerFrom(c, sess)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	in, appErr := parseAccountUpsert(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	row, appErr := h.svc.CreateMerchantAccount(c.Request.Context(), caller, actorFrom(c, sess), in)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusCreated, toChannelAccountDTO(row))
}

// GetAgentChannelAccounts 城市官方账号列表（GET /v1/agent/channel-accounts）。
func (h *Handler) GetAgentChannelAccounts(c *gin.Context, params httpapi.GetAgentChannelAccountsParams) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	caller, appErr := h.callerFrom(c, sess)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if !caller.PlatformAdmin && caller.City == nil {
		httpapi.WriteError(c, apperr.Forbidden("没有操作权限"))
		return
	}
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	rows, total, appErr := h.svc.ListAgentAccounts(c.Request.Context(), caller, toSvcPage(page))
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writePage(c, channelAccountDTOList(rows), page, total)
}

// PostAgentChannelAccounts 登记城市官方账号（POST /v1/agent/channel-accounts）。
func (h *Handler) PostAgentChannelAccounts(c *gin.Context) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	caller, appErr := h.callerFrom(c, sess)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if !caller.PlatformAdmin && caller.City == nil {
		httpapi.WriteError(c, apperr.Forbidden("没有操作权限"))
		return
	}
	in, appErr := parseAccountUpsert(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	row, appErr := h.svc.CreateAgentAccount(c.Request.Context(), caller, actorFrom(c, sess), in)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusCreated, toChannelAccountDTO(row))
}

// ---- 内容授权与内容池 ----

// GetContentLicenses 内容授权列表（GET /v1/content-licenses）。
func (h *Handler) GetContentLicenses(c *gin.Context, params httpapi.GetContentLicensesParams) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	caller, appErr := h.callerFrom(c, sess)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	rows, total, appErr := h.svc.ListContentLicenses(c.Request.Context(), caller, toSvcPage(page))
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writePage(c, contentLicenseDTOList(rows), page, total)
}

// PostContentLicense 授予内容使用范围（POST /v1/content/{id}/license）。
func (h *Handler) PostContentLicense(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	caller, appErr := h.callerFrom(c, sess)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.ContentLicenseRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	row, appErr := h.svc.CreateContentLicense(c.Request.Context(), caller, actorFrom(c, sess), id, LicenseInput{
		LicenseeType: string(req.LicenseeType),
		LicenseeID:   req.LicenseeId,
		Scope:        string(req.Scope),
		ExpiresAt:    req.ExpiresAt,
	})
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusCreated, toContentLicenseDTO(row))
}

// PostContentLicenseRevoke 撤回内容授权（POST /v1/content-licenses/{id}/revoke）。
func (h *Handler) PostContentLicenseRevoke(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	caller, appErr := h.callerFrom(c, sess)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	row, appErr := h.svc.RevokeContentLicense(c.Request.Context(), caller, actorFrom(c, sess), id)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusOK, toContentLicenseDTO(row))
}

// GetContentPool 城市内容池（GET /v1/content-pool）。
func (h *Handler) GetContentPool(c *gin.Context, params httpapi.GetContentPoolParams) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	caller, appErr := h.callerFrom(c, sess)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	rows, total, appErr := h.svc.GetContentPool(c.Request.Context(), caller, ptrStr(params.CityId), toSvcPage(page))
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writePage(c, contentPostDTOList(rows), page, total)
}

// GetAgentContentPool 城市内容池（GET /v1/agent/content-pool）。
func (h *Handler) GetAgentContentPool(c *gin.Context, params httpapi.GetAgentContentPoolParams) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	caller, appErr := h.callerFrom(c, sess)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if !caller.PlatformAdmin && caller.City == nil {
		httpapi.WriteError(c, apperr.Forbidden("没有操作权限"))
		return
	}
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	rows, total, appErr := h.svc.GetContentPool(c.Request.Context(), caller, "", toSvcPage(page))
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writePage(c, contentPostDTOList(rows), page, total)
}

// ---- 分发任务 ----

func parseTaskCreate(c *gin.Context) (TaskCreateInput, *apperr.E) {
	var in TaskCreateInput
	obj, appErr := requiredBody(c)
	if appErr != nil {
		return in, appErr
	}
	strField := func(key string, dst *string) *apperr.E {
		v, present, e := objStringPtr(obj, key)
		if e != nil {
			return e
		}
		if present && v != nil {
			*dst = *v
		}
		return nil
	}
	if err := strField("content_id", &in.ContentID); err != nil {
		return in, err
	}
	if err := strField("channel_account_id", &in.AccountID); err != nil {
		return in, err
	}
	if err := strField("license_id", &in.LicenseID); err != nil {
		return in, err
	}
	if err := strField("title", &in.Title); err != nil {
		return in, err
	}
	if err := strField("body", &in.Body); err != nil {
		return in, err
	}
	if media, present, e := obj.StrSlice("media_urls"); e != nil {
		return in, e
	} else if present {
		in.MediaURLs = media
	}
	if sched, present, e := obj.Time("scheduled_at"); e != nil {
		return in, e
	} else if present {
		in.ScheduledAt = sched
	}
	if key, _, e := obj.Str("idempotency_key"); e != nil {
		return in, e
	} else if key != nil {
		in.IdempotencyKey = strings.TrimSpace(*key)
	}
	if key := strings.TrimSpace(httpapi.IdempotencyKeyFrom(c)); key != "" {
		in.IdempotencyKey = key
	}
	return in, nil
}

func parseTaskPatch(c *gin.Context) (TaskPatch, *apperr.E) {
	var p TaskPatch
	obj, appErr := requiredBody(c)
	if appErr != nil {
		return p, appErr
	}
	if v, present, e := objStringPtr(obj, "title"); e != nil {
		return p, e
	} else if present {
		p.Title = v
	}
	if v, present, e := objStringPtr(obj, "body"); e != nil {
		return p, e
	} else if present {
		p.Body = v
	}
	if media, present, e := obj.StrSlice("media_urls"); e != nil {
		return p, e
	} else if present {
		m := media
		p.MediaURLs = &m
	}
	if sched, present, e := obj.Time("scheduled_at"); e != nil {
		return p, e
	} else if present {
		p.ScheduledAtSet = true
		p.ScheduledAt = sched
	}
	return p, nil
}

// GetDistributionTasks 分发任务列表（GET /v1/distribution-tasks）。
func (h *Handler) GetDistributionTasks(c *gin.Context, params httpapi.GetDistributionTasksParams) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	caller, appErr := h.callerFrom(c, sess)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	rows, total, appErr := h.svc.ListTasks(c.Request.Context(), caller, TaskListFilter{
		Page: toSvcPage(page), Status: ptrStr(params.Status), AccountID: ptrStr(params.AccountId),
	})
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writePage(c, taskDTOList(rows), page, total)
}

// PostDistributionTasks 创建分发任务（POST /v1/distribution-tasks，draft）。
func (h *Handler) PostDistributionTasks(c *gin.Context) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	caller, appErr := h.callerFrom(c, sess)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	in, appErr := parseTaskCreate(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	row, appErr := h.svc.CreateTask(c.Request.Context(), caller, actorFrom(c, sess), in, false)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusCreated, toTaskDTO(row))
}

// PostAgentDistributionTasks 创建城市号发布任务（POST /v1/agent/distribution-tasks）。
func (h *Handler) PostAgentDistributionTasks(c *gin.Context) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	caller, appErr := h.callerFrom(c, sess)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if !caller.PlatformAdmin && caller.City == nil {
		httpapi.WriteError(c, apperr.Forbidden("没有操作权限"))
		return
	}
	in, appErr := parseTaskCreate(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	row, appErr := h.svc.CreateTask(c.Request.Context(), caller, actorFrom(c, sess), in, true)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusCreated, toTaskDTO(row))
}

// GetDistributionTask 分发任务详情（GET /v1/distribution-tasks/{id}）。
func (h *Handler) GetDistributionTask(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	caller, appErr := h.callerFrom(c, sess)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	row, appErr := h.svc.GetTask(c.Request.Context(), caller, id)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusOK, toTaskDTO(row))
}

// PatchDistributionTask 更新分发任务（PATCH /v1/distribution-tasks/{id}）。
func (h *Handler) PatchDistributionTask(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	caller, appErr := h.callerFrom(c, sess)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	patch, appErr := parseTaskPatch(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	row, appErr := h.svc.UpdateTask(c.Request.Context(), caller, actorFrom(c, sess), id, patch)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusOK, toTaskDTO(row))
}

// PostDistributionTaskSubmit 提交分发任务审核（POST /v1/distribution-tasks/{id}/submit）。
func (h *Handler) PostDistributionTaskSubmit(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	caller, appErr := h.callerFrom(c, sess)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	row, appErr := h.svc.SubmitTask(c.Request.Context(), caller, actorFrom(c, sess), id)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusOK, toTaskDTO(row))
}

// PostDistributionTaskWithdraw 撤回分发任务（POST /v1/distribution-tasks/{id}/withdraw）。
func (h *Handler) PostDistributionTaskWithdraw(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	caller, appErr := h.callerFrom(c, sess)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	row, appErr := h.svc.WithdrawTask(c.Request.Context(), caller, actorFrom(c, sess), id)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusOK, toTaskDTO(row))
}

// PostDistributionTaskManualPublish 人工发布结果回填（POST /v1/distribution-tasks/{id}/manual-publish）。
func (h *Handler) PostDistributionTaskManualPublish(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	caller, appErr := h.callerFrom(c, sess)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.ManualPublishRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var result map[string]any
	if req.Result != nil {
		result = *req.Result
	}
	row, appErr := h.svc.ManualPublishTask(c.Request.Context(), caller, actorFrom(c, sess), id, ManualPublishInput{
		PublishRef: req.PublishRef, PublishURL: req.PublishUrl, PublishedAt: req.PublishedAt, Result: result,
	})
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusOK, toTaskDTO(row))
}

// GetDistributionTaskAttribution 分发归因数据（GET /v1/distribution-tasks/{id}/attribution）。
func (h *Handler) GetDistributionTaskAttribution(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	caller, appErr := h.callerFrom(c, sess)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	data, appErr := h.svc.GetTaskAttribution(c.Request.Context(), caller, id)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusOK, toAttributionDTO(data))
}

// ---- 平台后台分发任务审核 ----

// GetAdminDistributionTasks 分发任务列表（审核用，GET /v1/admin/distribution-tasks）。
func (h *Handler) GetAdminDistributionTasks(c *gin.Context, params httpapi.GetAdminDistributionTasksParams) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	caller, appErr := h.callerFrom(c, sess)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if !caller.PlatformAdmin {
		httpapi.WriteError(c, apperr.Forbidden("没有操作权限"))
		return
	}
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	rows, total, appErr := h.svc.ListTasks(c.Request.Context(), caller, TaskListFilter{
		Page: toSvcPage(page), Status: ptrStr(params.Status), AdminRoute: true,
	})
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writePage(c, taskDTOList(rows), page, total)
}

func approveNote(c *gin.Context) (string, *apperr.E) {
	obj, appErr := optionalBody(c)
	if appErr != nil || obj == nil {
		return "", appErr
	}
	v, _, e := obj.Str("note")
	if e != nil {
		return "", e
	}
	if v != nil {
		return strings.TrimSpace(*v), nil
	}
	return "", nil
}

// PostAdminDistributionTaskApprove 审核通过分发任务（POST /v1/admin/distribution-tasks/{id}/approve）。
func (h *Handler) PostAdminDistributionTaskApprove(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	caller, appErr := h.callerFrom(c, sess)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	note, appErr := approveNote(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	row, appErr := h.svc.ApproveTask(c.Request.Context(), caller, actorFrom(c, sess), id, note)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusOK, toTaskDTO(row))
}

// PostAdminDistributionTaskReject 驳回分发任务（POST /v1/admin/distribution-tasks/{id}/reject）。
func (h *Handler) PostAdminDistributionTaskReject(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	caller, appErr := h.callerFrom(c, sess)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	reason, appErr := approveNote(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	row, appErr := h.svc.RejectTask(c.Request.Context(), caller, actorFrom(c, sess), id, reason)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	writeJSON(c, http.StatusOK, toTaskDTO(row))
}

var _ = json.Marshal
