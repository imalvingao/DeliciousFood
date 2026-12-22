package ops

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
)

// Handler 是 ops 模块的 HTTP 处理器集合（由 internal/app 组合到 ServerInterface）。
// 授权范围由 service 基于会话 user_id + DB role_grant/agent/agent_city 解析，归属字段仅来自路由参数与授权上下文。
type Handler struct {
	svc Service
}

// NewHandler 构造 ops HTTP 处理器。
func NewHandler(svc Service) *Handler { return &Handler{svc: svc} }

func requireSession(c *gin.Context) (*httpapi.Session, *apperr.E) {
	sess, ok := httpapi.SessionFrom(c)
	if !ok || sess == nil || sess.UserID == "" {
		return nil, apperr.Unauthenticated("缺少认证令牌")
	}
	return sess, nil
}

func actorFrom(c *gin.Context, sess *httpapi.Session) Actor {
	role := ""
	if sess != nil && len(sess.Roles) > 0 {
		role = sess.Roles[0]
	}
	id := ""
	if sess != nil {
		id = sess.UserID
	}
	return Actor{
		ID:        id,
		Role:      role,
		RequestID: httpapi.RequestIDFrom(c),
		IP:        c.ClientIP(),
	}
}

func toPage(p httpapi.Page) Page {
	return Page{Page: p.Page, PageSize: p.PageSize}
}

func writeJSON(c *gin.Context, status int, body any) {
	c.JSON(status, body)
}

func writePage[T any](c *gin.Context, items []T, p httpapi.Page, total int64) {
	writeJSON(c, http.StatusOK, httpapi.PageResponse[T]{
		Items:    items,
		Page:     p.Page,
		PageSize: p.PageSize,
		Total:    int(total),
	})
}

// readOptionalJSONBody 读取请求体；空体（或仅空白）返回 present=false。
func readOptionalJSONBody(c *gin.Context) ([]byte, bool, *apperr.E) {
	if c.Request == nil || c.Request.Body == nil {
		return nil, false, nil
	}
	raw, err := io.ReadAll(c.Request.Body)
	if err != nil {
		return nil, false, apperr.Validation("请求体读取失败")
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, false, nil
	}
	return raw, true, nil
}

// optionalObjectBody 解析可选 JSON 对象请求体；空体返回 nil，非法 JSON/非对象返回 400。
func optionalObjectBody(c *gin.Context) (*httpapi.ObjectBody, *apperr.E) {
	raw, present, appErr := readOptionalJSONBody(c)
	if appErr != nil {
		return nil, appErr
	}
	if !present {
		return nil, nil
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(raw))
	return httpapi.BindObjectBody(c)
}

// pickStr 按别名顺序读取字符串字段，返回首个存在字段的值与存在性。
func pickStr(b *httpapi.ObjectBody, keys ...string) (*string, bool, *apperr.E) {
	for _, k := range keys {
		if b.Has(k) {
			return b.Str(k)
		}
	}
	return nil, false, nil
}

// pickTime 按别名顺序读取 RFC3339 时间字段。
func pickTime(b *httpapi.ObjectBody, keys ...string) (*time.Time, bool, *apperr.E) {
	for _, k := range keys {
		if b.Has(k) {
			return b.Time(k)
		}
	}
	return nil, false, nil
}

// pickRaw 按别名顺序读取原始 JSON 字段。
func pickRaw(b *httpapi.ObjectBody, keys ...string) (json.RawMessage, string, bool) {
	for _, k := range keys {
		if raw, ok := b.Raw(k); ok {
			return raw, k, true
		}
	}
	return nil, "", false
}

func invalidField(key, msg string) *apperr.E {
	return httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: key, Message: msg})
}

// ---- 平台端运营模板 ----

// GetAdminOperatingTemplates 运营模板分页列表（GET /v1/admin/operating-templates）。
func (h *Handler) GetAdminOperatingTemplates(c *gin.Context, params httpapi.GetAdminOperatingTemplatesParams) {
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
	rows, total, err := h.svc.ListAdminTemplates(c.Request.Context(), actorFrom(c, sess), strings.TrimSpace(c.Query("status")), strings.TrimSpace(c.Query("scope_type")), toPage(page))
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writePage(c, TemplateListDTO(rows), page, total)
}

// PostAdminOperatingTemplates 创建运营模板（POST /v1/admin/operating-templates）。
func (h *Handler) PostAdminOperatingTemplates(c *gin.Context) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	b, appErr := httpapi.BindObjectBody(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	in, appErr := templateInputFromBody(b)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	t, err := h.svc.CreateTemplate(c.Request.Context(), actorFrom(c, sess), in)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusCreated, TemplateFromModel(*t))
}

// PostAdminOperatingTemplatePublish 发布运营模板（POST /v1/admin/operating-templates/{id}/publish）。
func (h *Handler) PostAdminOperatingTemplatePublish(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	t, err := h.svc.PublishTemplate(c.Request.Context(), actorFrom(c, sess), id)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, TemplateFromModel(*t))
}

// PostAdminOperatingTemplateArchive 归档运营模板（POST /v1/admin/operating-templates/{id}/archive）。
func (h *Handler) PostAdminOperatingTemplateArchive(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	t, err := h.svc.ArchiveTemplate(c.Request.Context(), actorFrom(c, sess), id)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, TemplateFromModel(*t))
}

func templateInputFromBody(b *httpapi.ObjectBody) (TemplateInput, *apperr.E) {
	var in TemplateInput
	if v, _, appErr := pickStr(b, "title"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.Title = *v
	}
	if v, _, appErr := pickStr(b, "category"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.Category = *v
	}
	if v, _, appErr := pickStr(b, "content", "body_md", "body"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.Content = *v
	}
	if v, _, appErr := pickStr(b, "scope_type"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.ScopeType = *v
	}
	if v, _, appErr := pickStr(b, "scope_id"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.ScopeID = v
	}
	if v, _, appErr := pickStr(b, "city_id"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.CityID = v
	}
	if v, _, appErr := pickStr(b, "merchant_id"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.MerchantID = v
	}
	if v, _, appErr := pickStr(b, "status"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.Status = v
	}
	return in, nil
}

// ---- 代理/运营看板与授权范围 ----

// GetAgentDashboard 代理/运营看板（GET /v1/agent/dashboard）。
func (h *Handler) GetAgentDashboard(c *gin.Context) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	d, err := h.svc.GetAgentDashboard(c.Request.Context(), actorFrom(c, sess))
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, DashboardFromService(d))
}

// GetAgentCities 当前主体授权城市列表（GET /v1/agent/cities）。
func (h *Handler) GetAgentCities(c *gin.Context) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	cities, err := h.svc.ListAgentCities(c.Request.Context(), actorFrom(c, sess))
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, CityListDTO(cities))
}

// GetAgentMerchants 授权范围内商户分页列表（GET /v1/agent/merchants）。
func (h *Handler) GetAgentMerchants(c *gin.Context, params httpapi.GetAgentMerchantsParams) {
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
	rows, total, err := h.svc.ListAgentMerchants(c.Request.Context(), actorFrom(c, sess), strings.TrimSpace(c.Query("status")), toPage(page))
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writePage(c, MerchantListDTO(rows), page, total)
}

// GetAgentMerchant 授权范围内商户详情（GET /v1/agent/merchants/{id}）。
func (h *Handler) GetAgentMerchant(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	m, err := h.svc.GetAgentMerchant(c.Request.Context(), actorFrom(c, sess), id)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, MerchantFromRow(*m))
}

// ---- 招募线索 ----

// GetAgentLeads 线索分页列表（GET /v1/agent/leads）。
func (h *Handler) GetAgentLeads(c *gin.Context, params httpapi.GetAgentLeadsParams) {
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
	stage := ""
	if params.Stage != nil {
		stage = *params.Stage
	}
	rows, total, err := h.svc.ListLeads(c.Request.Context(), actorFrom(c, sess), LeadListFilter{Stage: stage}, toPage(page))
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writePage(c, LeadListDTO(rows), page, total)
}

// PostAgentLeads 创建线索（POST /v1/agent/leads）。
func (h *Handler) PostAgentLeads(c *gin.Context) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	b, appErr := httpapi.BindObjectBody(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	in, appErr := leadInputFromBody(b)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	l, err := h.svc.CreateLead(c.Request.Context(), actorFrom(c, sess), in)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusCreated, LeadFromModel(*l))
}

// GetAgentLead 线索详情（GET /v1/agent/leads/{id}）。
func (h *Handler) GetAgentLead(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	l, err := h.svc.GetLead(c.Request.Context(), actorFrom(c, sess), id)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, LeadFromModel(*l))
}

// PatchAgentLead 更新线索（PATCH /v1/agent/leads/{id}）。
func (h *Handler) PatchAgentLead(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	b, appErr := httpapi.BindObjectBody(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	p, appErr := leadPatchFromBody(b)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	l, err := h.svc.UpdateLead(c.Request.Context(), actorFrom(c, sess), id, p)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, LeadFromModel(*l))
}

// PostAgentLeadStage 推进线索阶段（POST /v1/agent/leads/{id}/stage）。
func (h *Handler) PostAgentLeadStage(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	b, appErr := httpapi.BindObjectBody(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	stageVal, _, appErr := pickStr(b, "stage")
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	stage := ""
	if stageVal != nil {
		stage = *stageVal
	}
	noteVal, _, appErr := pickStr(b, "note", "stage_note", "remark")
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	note := ""
	if noteVal != nil {
		note = *noteVal
	}
	l, err := h.svc.AdvanceLeadStage(c.Request.Context(), actorFrom(c, sess), id, stage, note)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, LeadFromModel(*l))
}

// PostAgentLeadConvert 线索转化入驻（POST /v1/agent/leads/{id}/convert）。
func (h *Handler) PostAgentLeadConvert(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	b, appErr := optionalObjectBody(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var in LeadConvertInput
	if b != nil {
		if v, _, appErr := pickStr(b, "owner_user_id"); appErr != nil {
			httpapi.WriteError(c, appErr)
			return
		} else if v != nil {
			in.OwnerUserID = v
		}
		if v, _, appErr := pickStr(b, "owner_phone"); appErr != nil {
			httpapi.WriteError(c, appErr)
			return
		} else if v != nil {
			in.OwnerPhone = v
		}
		if v, _, appErr := pickStr(b, "merchant_name", "name"); appErr != nil {
			httpapi.WriteError(c, appErr)
			return
		} else if v != nil {
			in.MerchantName = v
		}
		if v, _, appErr := pickStr(b, "category"); appErr != nil {
			httpapi.WriteError(c, appErr)
			return
		} else if v != nil {
			in.Category = v
		}
		if v, _, appErr := pickStr(b, "description"); appErr != nil {
			httpapi.WriteError(c, appErr)
			return
		} else if v != nil {
			in.Description = v
		}
		if v, _, appErr := pickStr(b, "address"); appErr != nil {
			httpapi.WriteError(c, appErr)
			return
		} else if v != nil {
			in.Address = v
		}
		if v, _, appErr := pickStr(b, "phone"); appErr != nil {
			httpapi.WriteError(c, appErr)
			return
		} else if v != nil {
			in.Phone = v
		}
	}
	l, err := h.svc.ConvertLead(c.Request.Context(), actorFrom(c, sess), id, in)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, LeadFromModel(*l))
}

func leadInputFromBody(b *httpapi.ObjectBody) (LeadInput, *apperr.E) {
	var in LeadInput
	if v, _, appErr := pickStr(b, "merchant_name", "name"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.MerchantName = *v
	}
	if v, _, appErr := pickStr(b, "contact_name"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.ContactName = v
	}
	if v, _, appErr := pickStr(b, "contact_phone"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.ContactPhone = v
	}
	if v, _, appErr := pickStr(b, "address"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.Address = v
	}
	if v, _, appErr := pickStr(b, "source"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.Source = v
	}
	if v, _, appErr := pickStr(b, "notes", "note"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.Notes = v
	}
	if v, _, appErr := pickStr(b, "city_id"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.CityID = *v
	}
	if v, _, appErr := pickStr(b, "agent_id"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.AgentID = v
	}
	if v, _, appErr := pickStr(b, "owner_user_id"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.OwnerUserID = v
	}
	if v, _, appErr := pickStr(b, "stage"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.Stage = v
	}
	if tv, present, appErr := pickTime(b, "next_action_at", "next_follow_up_at"); appErr != nil {
		return in, appErr
	} else if present && tv != nil {
		in.NextActionAt = tv
	}
	return in, nil
}

func leadPatchFromBody(b *httpapi.ObjectBody) (LeadPatch, *apperr.E) {
	var p LeadPatch
	if v, present, appErr := pickStr(b, "merchant_name", "name"); appErr != nil {
		return p, appErr
	} else if present {
		p.SetMerchantName = true
		if v != nil {
			p.MerchantName = *v
		}
	}
	if v, present, appErr := pickStr(b, "contact_name"); appErr != nil {
		return p, appErr
	} else if present {
		p.SetContactName = true
		p.ContactName = v
	}
	if v, present, appErr := pickStr(b, "contact_phone"); appErr != nil {
		return p, appErr
	} else if present {
		p.SetContactPhone = true
		p.ContactPhone = v
	}
	if v, present, appErr := pickStr(b, "address"); appErr != nil {
		return p, appErr
	} else if present {
		p.SetAddress = true
		p.Address = v
	}
	if v, present, appErr := pickStr(b, "source"); appErr != nil {
		return p, appErr
	} else if present {
		p.SetSource = true
		p.Source = v
	}
	if v, present, appErr := pickStr(b, "notes", "note"); appErr != nil {
		return p, appErr
	} else if present {
		p.SetNotes = true
		p.Notes = v
	}
	if tv, present, appErr := pickTime(b, "next_action_at", "next_follow_up_at"); appErr != nil {
		return p, appErr
	} else if present {
		p.SetNextActionAt = true
		if tv != nil {
			p.NextActionAt = tv
		}
	}
	if v, present, appErr := pickStr(b, "owner_user_id"); appErr != nil {
		return p, appErr
	} else if present {
		p.SetOwnerUserID = true
		p.OwnerUserID = v
	}
	if v, present, appErr := pickStr(b, "city_id"); appErr != nil {
		return p, appErr
	} else if present {
		p.SetCityID = true
		if v != nil {
			p.CityID = *v
		}
	}
	if v, present, appErr := pickStr(b, "stage"); appErr != nil {
		return p, appErr
	} else if present {
		p.SetStage = true
		if v != nil {
			p.Stage = *v
		}
	}
	return p, nil
}

// ---- 运营模板（代理侧） ----

// GetAgentTemplates 已发布运营模板分页列表（GET /v1/agent/templates）。
func (h *Handler) GetAgentTemplates(c *gin.Context, params httpapi.GetAgentTemplatesParams) {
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
	rows, total, err := h.svc.ListPublishedTemplates(c.Request.Context(), actorFrom(c, sess), toPage(page))
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writePage(c, TemplateListDTO(rows), page, total)
}

// ---- 培训任务 ----

// GetAgentTrainingTasks 培训任务分页列表（GET /v1/agent/training-tasks）。
func (h *Handler) GetAgentTrainingTasks(c *gin.Context, params httpapi.GetAgentTrainingTasksParams) {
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
	status := ""
	if params.Status != nil {
		status = *params.Status
	}
	rows, total, err := h.svc.ListTrainingTasks(c.Request.Context(), actorFrom(c, sess), status, toPage(page))
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writePage(c, TrainingTaskListDTO(rows), page, total)
}

// PostAgentTrainingTasks 创建并分配培训任务（POST /v1/agent/training-tasks）。
func (h *Handler) PostAgentTrainingTasks(c *gin.Context) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	b, appErr := httpapi.BindObjectBody(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	in, appErr := trainingInputFromBody(b)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	t, err := h.svc.CreateTrainingTask(c.Request.Context(), actorFrom(c, sess), in)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusCreated, TrainingTaskFromModel(*t))
}

// PatchAgentTrainingTask 更新/反馈培训任务（PATCH /v1/agent/training-tasks/{id}）。
func (h *Handler) PatchAgentTrainingTask(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	b, appErr := httpapi.BindObjectBody(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	p, appErr := trainingPatchFromBody(b)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	t, err := h.svc.PatchTrainingTask(c.Request.Context(), actorFrom(c, sess), id, p)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, TrainingTaskFromModel(*t))
}

func trainingInputFromBody(b *httpapi.ObjectBody) (TrainingTaskInput, *apperr.E) {
	var in TrainingTaskInput
	if v, _, appErr := pickStr(b, "title"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.Title = *v
	}
	if v, _, appErr := pickStr(b, "description"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.Description = v
	}
	if v, _, appErr := pickStr(b, "owner_type"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.OwnerType = *v
	}
	if v, _, appErr := pickStr(b, "owner_id"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.OwnerID = *v
	}
	if v, _, appErr := pickStr(b, "merchant_id"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.MerchantID = v
	}
	if v, _, appErr := pickStr(b, "agent_id"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.AgentID = v
	}
	if v, _, appErr := pickStr(b, "template_id"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.TemplateID = v
	}
	if v, _, appErr := pickStr(b, "assignee_user_id", "assignee_id"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.AssigneeUserID = v
	}
	if tv, present, appErr := pickTime(b, "due_at"); appErr != nil {
		return in, appErr
	} else if present && tv != nil {
		in.DueAt = tv
	}
	if v, _, appErr := pickStr(b, "city_id"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.CityID = v
	}
	return in, nil
}

func trainingPatchFromBody(b *httpapi.ObjectBody) (TrainingTaskPatch, *apperr.E) {
	var p TrainingTaskPatch
	if v, present, appErr := pickStr(b, "title"); appErr != nil {
		return p, appErr
	} else if present {
		p.SetTitle = true
		if v != nil {
			p.Title = *v
		}
	}
	if v, present, appErr := pickStr(b, "description"); appErr != nil {
		return p, appErr
	} else if present {
		p.SetDescription = true
		p.Description = v
	}
	if v, present, appErr := pickStr(b, "assignee_user_id", "assignee_id"); appErr != nil {
		return p, appErr
	} else if present {
		p.SetAssignee = true
		p.AssigneeUserID = v
	}
	if tv, present, appErr := pickTime(b, "due_at"); appErr != nil {
		return p, appErr
	} else if present {
		p.SetDueAt = true
		if tv != nil {
			p.DueAt = tv
		}
	}
	if v, present, appErr := pickStr(b, "status"); appErr != nil {
		return p, appErr
	} else if present {
		p.SetStatus = true
		if v != nil {
			p.Status = *v
		}
	}
	if raw, key, present := pickRaw(b, "feedback", "result"); present {
		if strings.TrimSpace(string(raw)) == "null" {
			p.SetFeedback = true
			p.Feedback = nil
		} else {
			var fb map[string]any
			if err := json.Unmarshal(raw, &fb); err != nil {
				return p, invalidField(key, "必须为 JSON 对象")
			}
			p.SetFeedback = true
			p.Feedback = fb
		}
	}
	return p, nil
}

// ---- 巡检记录 ----

// GetAgentInspections 巡检记录分页列表（GET /v1/agent/inspections）。
func (h *Handler) GetAgentInspections(c *gin.Context, params httpapi.GetAgentInspectionsParams) {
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
	rows, total, err := h.svc.ListInspections(c.Request.Context(), actorFrom(c, sess), toPage(page))
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writePage(c, InspectionListDTO(rows), page, total)
}

// PostAgentInspections 提交巡检记录（POST /v1/agent/inspections）。
func (h *Handler) PostAgentInspections(c *gin.Context) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	b, appErr := httpapi.BindObjectBody(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	in, appErr := inspectionInputFromBody(b)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	rec, err := h.svc.CreateInspection(c.Request.Context(), actorFrom(c, sess), in)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusCreated, InspectionFromModel(*rec))
}

func inspectionInputFromBody(b *httpapi.ObjectBody) (InspectionInput, *apperr.E) {
	var in InspectionInput
	if v, _, appErr := pickStr(b, "merchant_id"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.MerchantID = *v
	}
	if v, _, appErr := pickStr(b, "agent_id"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.AgentID = v
	}
	if tv, present, appErr := pickTime(b, "inspected_at"); appErr != nil {
		return in, appErr
	} else if present && tv != nil {
		in.InspectedAt = tv
	}
	if raw, key, present := pickRaw(b, "score"); present {
		if strings.TrimSpace(string(raw)) != "null" {
			var f float64
			if err := json.Unmarshal(raw, &f); err != nil {
				return in, invalidField(key, "必须为数字")
			}
			sc := int(f)
			in.Score = &sc
		}
	}
	if raw, key, present := pickRaw(b, "findings"); present {
		in.FindingsSet = true
		if strings.TrimSpace(string(raw)) != "null" {
			var fs []FindingInput
			if err := json.Unmarshal(raw, &fs); err != nil {
				return in, invalidField(key, "必须为检查项数组")
			}
			in.Findings = fs
		}
	}
	if raw, key, present := pickRaw(b, "checklist"); present {
		if strings.TrimSpace(string(raw)) != "null" {
			var v any
			if err := json.Unmarshal(raw, &v); err != nil {
				return in, invalidField(key, "格式非法")
			}
			in.Checklist = v
		}
	}
	if raw, key, present := pickRaw(b, "attachments"); present {
		if strings.TrimSpace(string(raw)) != "null" {
			var v any
			if err := json.Unmarshal(raw, &v); err != nil {
				return in, invalidField(key, "格式非法")
			}
			in.Attachments = v
		}
	}
	if v, present, appErr := b.StrSlice("media_urls"); appErr != nil {
		return in, appErr
	} else if present {
		in.MediaURLs = v
		in.MediaURLsSet = true
	}
	if v, _, appErr := pickStr(b, "note"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.Note = v
	}
	if v, _, appErr := pickStr(b, "result"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.Result = v
	}
	if v, _, appErr := pickStr(b, "rectification_note"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.RectificationNote = v
	}
	if v, _, appErr := pickStr(b, "status"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.Status = v
	}
	return in, nil
}

// ---- 服务工单 ----

// GetAgentServiceTickets 服务工单分页列表（GET /v1/agent/service-tickets）。
func (h *Handler) GetAgentServiceTickets(c *gin.Context, params httpapi.GetAgentServiceTicketsParams) {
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
	status := ""
	if params.Status != nil {
		status = *params.Status
	}
	rows, total, err := h.svc.ListServiceTickets(c.Request.Context(), actorFrom(c, sess), status, toPage(page))
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writePage(c, ServiceTicketListDTO(rows), page, total)
}

// PostAgentServiceTickets 创建服务工单（POST /v1/agent/service-tickets）。
func (h *Handler) PostAgentServiceTickets(c *gin.Context) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	b, appErr := httpapi.BindObjectBody(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	in, appErr := ticketInputFromBody(b)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	t, err := h.svc.CreateServiceTicket(c.Request.Context(), actorFrom(c, sess), in)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusCreated, ServiceTicketFromModel(*t))
}

// PatchAgentServiceTicket 更新/指派/处理/关闭服务工单（PATCH /v1/agent/service-tickets/{id}）。
func (h *Handler) PatchAgentServiceTicket(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	b, appErr := httpapi.BindObjectBody(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	p, appErr := ticketPatchFromBody(b)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	t, err := h.svc.PatchServiceTicket(c.Request.Context(), actorFrom(c, sess), id, p)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, ServiceTicketFromModel(*t))
}

func ticketInputFromBody(b *httpapi.ObjectBody) (ServiceTicketInput, *apperr.E) {
	var in ServiceTicketInput
	if v, _, appErr := pickStr(b, "merchant_id"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.MerchantID = *v
	}
	if v, _, appErr := pickStr(b, "agent_id"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.AgentID = v
	}
	if v, _, appErr := pickStr(b, "type"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.Type = *v
	}
	if v, _, appErr := pickStr(b, "priority"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.Priority = *v
	}
	if v, _, appErr := pickStr(b, "title"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.Title = *v
	}
	if v, _, appErr := pickStr(b, "description"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.Description = v
	}
	if v, _, appErr := pickStr(b, "assignee_user_id", "assignee_id"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.AssigneeUserID = v
	}
	if v, _, appErr := pickStr(b, "related_booking_id"); appErr != nil {
		return in, appErr
	} else if v != nil {
		in.RelatedBookingID = v
	}
	return in, nil
}

func ticketPatchFromBody(b *httpapi.ObjectBody) (ServiceTicketPatch, *apperr.E) {
	var p ServiceTicketPatch
	if v, present, appErr := pickStr(b, "title"); appErr != nil {
		return p, appErr
	} else if present {
		p.SetTitle = true
		if v != nil {
			p.Title = *v
		}
	}
	if v, present, appErr := pickStr(b, "description"); appErr != nil {
		return p, appErr
	} else if present {
		p.SetDescription = true
		p.Description = v
	}
	if v, present, appErr := pickStr(b, "priority"); appErr != nil {
		return p, appErr
	} else if present {
		p.SetPriority = true
		if v != nil {
			p.Priority = *v
		}
	}
	if v, present, appErr := pickStr(b, "status"); appErr != nil {
		return p, appErr
	} else if present {
		p.SetStatus = true
		if v != nil {
			p.Status = *v
		}
	}
	if v, present, appErr := pickStr(b, "assignee_user_id", "assignee_id"); appErr != nil {
		return p, appErr
	} else if present {
		p.SetAssignee = true
		p.AssigneeUserID = v
	}
	if v, present, appErr := pickStr(b, "resolution"); appErr != nil {
		return p, appErr
	} else if present {
		p.SetResolution = true
		p.Resolution = v
	}
	return p, nil
}
