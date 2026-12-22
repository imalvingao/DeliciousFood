package org

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
)

// RolePlatformAdmin 是平台管理员角色名（§3.1；细粒度权限由 T05 authz 接管）。
const RolePlatformAdmin = "platform_admin"

// Handler 是 org 模块的 HTTP 处理器集合（由 internal/app 组合到 ServerInterface）。
type Handler struct {
	svc Service
}

// NewHandler 构造 org HTTP 处理器。
func NewHandler(svc Service) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) actor(c *gin.Context, role string) Actor {
	statusRole := role
	return Actor{
		ID:        sessionUserID(c),
		Role:      statusRole,
		RequestID: httpapi.RequestIDFrom(c),
		IP:        c.ClientIP(),
	}
}

func sessionUserID(c *gin.Context) string {
	if sess, ok := httpapi.SessionFrom(c); ok {
		return sess.UserID
	}
	return ""
}

// requirePlatformAdmin 校验平台管理员会话：无会话 401，角色不符 403（T05 Authz 落地前的 T04 守卫）。
func requirePlatformAdmin(c *gin.Context) (*httpapi.Session, *apperr.E) {
	sess, ok := httpapi.SessionFrom(c)
	if !ok || sess == nil || sess.UserID == "" {
		return nil, apperr.Unauthenticated("缺少认证令牌")
	}
	if !sess.HasRole(RolePlatformAdmin) {
		return nil, apperr.Forbidden("没有操作权限")
	}
	return sess, nil
}

func toPage(p httpapi.Page) Page {
	return Page{Page: p.Page, PageSize: p.PageSize}
}

func writeJSON(c *gin.Context, status int, body any) {
	c.JSON(status, body)
}

func writeNoContent(c *gin.Context) {
	c.Status(http.StatusNoContent)
}

func writePage[T any](c *gin.Context, items []T, p httpapi.Page, total int64) {
	writeJSON(c, http.StatusOK, httpapi.PageResponse[T]{
		Items:    items,
		Page:     p.Page,
		PageSize: p.PageSize,
		Total:    int(total),
	})
}

// ---- 城市 ----

// GetCities 公开城市列表（仅 active）。
func (h *Handler) GetCities(c *gin.Context) {
	rows, err := h.svc.ListActiveCities(c.Request.Context())
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, CityListDTO(rows))
}

// GetAdminCities 城市分页列表（平台管理员）。
func (h *Handler) GetAdminCities(c *gin.Context, params httpapi.GetAdminCitiesParams) {
	if _, appErr := requirePlatformAdmin(c); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	rows, total, err := h.svc.ListCities(c.Request.Context(), CityListFilter{}, toPage(page))
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writePage(c, CityListDTO(rows), page, total)
}

func cityInputFromRequest(req httpapi.CityUpsertRequest) CityInput {
	var status *string
	if req.Status != nil {
		v := string(*req.Status)
		status = &v
	}
	return CityInput{Code: req.Code, Name: req.Name, Timezone: req.Timezone, Status: status}
}

// PostAdminCities 创建城市。
func (h *Handler) PostAdminCities(c *gin.Context) {
	if _, appErr := requirePlatformAdmin(c); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.CityUpsertRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	city, err := h.svc.CreateCity(c.Request.Context(), h.actor(c, RolePlatformAdmin), cityInputFromRequest(req))
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusCreated, CityDTO(*city))
}

// PatchAdminCity 更新城市。
func (h *Handler) PatchAdminCity(c *gin.Context, id string) {
	if _, appErr := requirePlatformAdmin(c); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.CityUpsertRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	city, err := h.svc.UpdateCity(c.Request.Context(), h.actor(c, RolePlatformAdmin), id, cityInputFromRequest(req))
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, CityDTO(*city))
}

// ---- 商户 ----

// GetAdminMerchants 商户分页列表（可按 city_id/status 过滤）。
func (h *Handler) GetAdminMerchants(c *gin.Context, params httpapi.GetAdminMerchantsParams) {
	if _, appErr := requirePlatformAdmin(c); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	rows, total, err := h.svc.ListMerchants(c.Request.Context(), MerchantFilter{CityID: params.CityId, Status: params.Status}, toPage(page))
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writePage(c, MerchantListDTO(rows), page, total)
}

// GetAdminMerchant 商户详情（平台管理员）。
func (h *Handler) GetAdminMerchant(c *gin.Context, id string) {
	if _, appErr := requirePlatformAdmin(c); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	m, err := h.svc.GetMerchant(c.Request.Context(), id)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, MerchantDTO(*m))
}

// PostAdminMerchants 创建商户。
func (h *Handler) PostAdminMerchants(c *gin.Context) {
	if _, appErr := requirePlatformAdmin(c); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	body, appErr := httpapi.BindObjectBody(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var in MerchantInput
	var v *string
	if v, _, appErr = body.Str("name"); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	in.Name = derefStr(v)
	if v, _, appErr = body.Str("city_id"); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	in.CityID = derefStr(v)
	if in.OwnerUserID, _, appErr = body.Str("owner_user_id"); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if in.Category, _, appErr = body.Str("category"); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if in.Description, _, appErr = body.Str("description"); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if in.Address, _, appErr = body.Str("address"); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if in.Phone, _, appErr = body.Str("phone"); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if in.Lat, _, appErr = body.Float("lat"); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if in.Lng, _, appErr = body.Float("lng"); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if in.Status, _, appErr = body.Str("status"); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	m, err := h.svc.CreateMerchant(c.Request.Context(), h.actor(c, RolePlatformAdmin), in)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusCreated, MerchantDTO(*m))
}

func merchantPatchFromBody(body *httpapi.ObjectBody) (MerchantPatch, *apperr.E) {
	var p MerchantPatch
	var v *string
	var f *float64
	var appErr *apperr.E
	if v, p.SetName, appErr = body.Str("name"); appErr != nil {
		return p, appErr
	}
	if p.SetName {
		if v == nil {
			p.Name = ""
		} else {
			p.Name = *v
		}
	}
	if v, p.SetCategory, appErr = body.Str("category"); appErr != nil {
		return p, appErr
	}
	if p.SetCategory {
		p.Category = v
	}
	if v, p.SetDescription, appErr = body.Str("description"); appErr != nil {
		return p, appErr
	}
	if p.SetDescription {
		p.Description = v
	}
	if v, p.SetAddress, appErr = body.Str("address"); appErr != nil {
		return p, appErr
	}
	if p.SetAddress {
		p.Address = v
	}
	if v, p.SetPhone, appErr = body.Str("phone"); appErr != nil {
		return p, appErr
	}
	if p.SetPhone {
		p.Phone = v
	}
	if v, p.SetOwnerUserID, appErr = body.Str("owner_user_id"); appErr != nil {
		return p, appErr
	}
	if p.SetOwnerUserID {
		p.OwnerUserID = v
	}
	if f, p.SetLat, appErr = body.Float("lat"); appErr != nil {
		return p, appErr
	}
	if p.SetLat {
		p.Lat = f
	}
	if f, p.SetLng, appErr = body.Float("lng"); appErr != nil {
		return p, appErr
	}
	if p.SetLng {
		p.Lng = f
	}
	if v, p.SetStatus, appErr = body.Str("status"); appErr != nil {
		return p, appErr
	}
	if p.SetStatus {
		if v == nil {
			p.Status = ""
		} else {
			p.Status = *v
		}
	}
	return p, nil
}

// PatchAdminMerchant 更新商户（资料/状态/管理员；不修改 city_id）。
func (h *Handler) PatchAdminMerchant(c *gin.Context, id string) {
	if _, appErr := requirePlatformAdmin(c); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	body, appErr := httpapi.BindObjectBody(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	p, appErr := merchantPatchFromBody(body)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	m, err := h.svc.UpdateMerchant(c.Request.Context(), h.actor(c, RolePlatformAdmin), id, p)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, MerchantDTO(*m))
}

// PostAdminMerchantBindAgent 绑定商户代理。
func (h *Handler) PostAdminMerchantBindAgent(c *gin.Context, id string) {
	if _, appErr := requirePlatformAdmin(c); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	body, appErr := httpapi.BindObjectBody(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	agentID, _, appErr := body.Str("agent_id")
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	reason, _, appErr := body.Str("reason")
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	m, err := h.svc.BindMerchantAgent(c.Request.Context(), h.actor(c, RolePlatformAdmin), id, derefStr(agentID), derefStr(reason))
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, MerchantDTO(*m))
}

// PostAdminMerchantTransferCity 转移商户所属城市。
func (h *Handler) PostAdminMerchantTransferCity(c *gin.Context, id string) {
	if _, appErr := requirePlatformAdmin(c); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	body, appErr := httpapi.BindObjectBody(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	cityID, _, appErr := body.Str("city_id")
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	reason, _, appErr := body.Str("reason")
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	m, err := h.svc.TransferMerchantCity(c.Request.Context(), h.actor(c, RolePlatformAdmin), id, derefStr(cityID), derefStr(reason))
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, MerchantDTO(*m))
}

// GetMerchant 公开商户主页信息（仅 active；其余统一 404）。
func (h *Handler) GetMerchant(c *gin.Context, id string) {
	m, err := h.svc.GetPublicMerchant(c.Request.Context(), id)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, MerchantPublicDTO(*m))
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// ---- 代理 ----

// GetAdminAgents 代理分页列表。
func (h *Handler) GetAdminAgents(c *gin.Context, params httpapi.GetAdminAgentsParams) {
	if _, appErr := requirePlatformAdmin(c); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	rows, total, err := h.svc.ListAgents(c.Request.Context(), toPage(page))
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writePage(c, AgentListDTO(rows), page, total)
}

// PostAdminAgents 新建代理。
func (h *Handler) PostAdminAgents(c *gin.Context) {
	if _, appErr := requirePlatformAdmin(c); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	body, appErr := httpapi.BindObjectBody(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var in AgentInput
	var v *string
	if v, _, appErr = body.Str("name"); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	in.Name = derefStr(v)
	if in.UserID, _, appErr = body.Str("user_id"); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if in.ContactName, _, appErr = body.Str("contact_name"); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if in.ContactPhone, _, appErr = body.Str("contact_phone"); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if in.Status, _, appErr = body.Str("status"); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	a, err := h.svc.CreateAgent(c.Request.Context(), h.actor(c, RolePlatformAdmin), in)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusCreated, AgentDTO(*a))
}

// PatchAdminAgent 更新代理。
func (h *Handler) PatchAdminAgent(c *gin.Context, id string) {
	if _, appErr := requirePlatformAdmin(c); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	body, appErr := httpapi.BindObjectBody(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var p AgentPatch
	var v *string
	if v, p.SetName, appErr = body.Str("name"); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if p.SetName {
		p.Name = derefStr(v)
	}
	if v, p.SetUserID, appErr = body.Str("user_id"); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if p.SetUserID {
		p.UserID = v
	}
	if v, p.SetContactName, appErr = body.Str("contact_name"); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if p.SetContactName {
		p.ContactName = v
	}
	if v, p.SetContactPhone, appErr = body.Str("contact_phone"); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if p.SetContactPhone {
		p.ContactPhone = v
	}
	if v, p.SetStatus, appErr = body.Str("status"); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if p.SetStatus {
		p.Status = derefStr(v)
	}
	a, err := h.svc.UpdateAgent(c.Request.Context(), h.actor(c, RolePlatformAdmin), id, p)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, AgentDTO(*a))
}

// PostAdminAgentCities 授权代理城市（valid_from / valid_to 时间不重叠）。
func (h *Handler) PostAdminAgentCities(c *gin.Context, id string) {
	if _, appErr := requirePlatformAdmin(c); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	body, appErr := httpapi.BindObjectBody(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var in AgentCityInput
	var v *string
	if v, _, appErr = body.Str("city_id"); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	in.CityID = derefStr(v)
	if in.ValidFrom, _, appErr = body.Time("valid_from"); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if in.ValidTo, _, appErr = body.Time("valid_to"); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	a, err := h.svc.GrantAgentCity(c.Request.Context(), h.actor(c, RolePlatformAdmin), id, in)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, AgentDTO(*a))
}

// DeleteAdminAgentCity 收回代理城市授权。
func (h *Handler) DeleteAdminAgentCity(c *gin.Context, id string, cityID string) {
	if _, appErr := requirePlatformAdmin(c); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if err := h.svc.RevokeAgentCity(c.Request.Context(), h.actor(c, RolePlatformAdmin), id, cityID); err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeNoContent(c)
}

// ---- 功能开关 ----

// GetAdminFeatureFlags 查询功能开关（可按 scope_type/scope_id 过滤）。
func (h *Handler) GetAdminFeatureFlags(c *gin.Context, params httpapi.GetAdminFeatureFlagsParams) {
	if _, appErr := requirePlatformAdmin(c); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	rows, err := h.svc.ListFlags(c.Request.Context(), params.ScopeType, params.ScopeId)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, FeatureFlagListDTO(rows))
}

// PutAdminFeatureFlags 写入功能开关（生成新 config_version 并记录历史与审计）。
func (h *Handler) PutAdminFeatureFlags(c *gin.Context) {
	if _, appErr := requirePlatformAdmin(c); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.FeatureFlagUpdateRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	in := FeatureFlagUpdate{
		ScopeType:  string(req.ScopeType),
		ScopeID:    derefStr(req.ScopeId),
		FeatureKey: string(req.FeatureKey),
		Enabled:    req.Enabled,
		ValueJSON:  req.ValueJson,
		Reason:     derefStr(req.Reason),
	}
	flag, err := h.svc.PutFlag(c.Request.Context(), h.actor(c, RolePlatformAdmin), in)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, FeatureFlagDTO(*flag))
}

// GetAdminFeatureFlagHistory 开关历史分页查询。
func (h *Handler) GetAdminFeatureFlagHistory(c *gin.Context, params httpapi.GetAdminFeatureFlagHistoryParams) {
	if _, appErr := requirePlatformAdmin(c); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	rows, total, err := h.svc.ListFlagHistory(c.Request.Context(), FlagHistoryFilter{
		ScopeType:  params.ScopeType,
		ScopeID:    params.ScopeId,
		FeatureKey: params.FeatureKey,
	}, toPage(page))
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writePage(c, FeatureFlagHistoryListDTO(rows), page, total)
}

// PostAdminFeatureFlagKill 一键全局关闭某 feature（killed=true）。
func (h *Handler) PostAdminFeatureFlagKill(c *gin.Context) {
	if _, appErr := requirePlatformAdmin(c); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.FeatureFlagKillRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	flag, err := h.svc.KillFlag(c.Request.Context(), h.actor(c, RolePlatformAdmin), string(req.FeatureKey), derefStr(req.Reason))
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, FeatureFlagDTO(*flag))
}

// PostAdminFeatureFlagRollback 回滚开关到指定版本的历史 before 值（生成新版本）。
func (h *Handler) PostAdminFeatureFlagRollback(c *gin.Context, id string) {
	if _, appErr := requirePlatformAdmin(c); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.FeatureFlagRollbackRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	flag, err := h.svc.RollbackFlag(c.Request.Context(), h.actor(c, RolePlatformAdmin), id, req.Version, derefStr(req.Reason))
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, FeatureFlagDTO(*flag))
}

// ---- 试点白名单 ----

// GetAdminPilotWhitelist 白名单分页列表。
func (h *Handler) GetAdminPilotWhitelist(c *gin.Context, params httpapi.GetAdminPilotWhitelistParams) {
	if _, appErr := requirePlatformAdmin(c); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var scopeType *string
	if params.ScopeType != nil && strings.TrimSpace(*params.ScopeType) != "" {
		v := strings.TrimSpace(*params.ScopeType)
		scopeType = &v
	}
	rows, total, err := h.svc.ListPilotWhitelist(c.Request.Context(), scopeType, toPage(page))
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writePage(c, PilotWhitelistListDTO(rows), page, total)
}

// PostAdminPilotWhitelist 新增/更新白名单条目。
func (h *Handler) PostAdminPilotWhitelist(c *gin.Context) {
	if _, appErr := requirePlatformAdmin(c); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.PilotWhitelistRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	row, err := h.svc.UpsertPilotWhitelist(c.Request.Context(), h.actor(c, RolePlatformAdmin), PilotWhitelistInput{
		ScopeType: string(req.ScopeType),
		ScopeID:   req.ScopeId,
		ExpiresAt: req.ExpiresAt,
		Note:      req.Note,
	})
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusCreated, PilotWhitelistEntryDTO(*row))
}

// DeleteAdminPilotWhitelist 移除白名单条目。
func (h *Handler) DeleteAdminPilotWhitelist(c *gin.Context, params httpapi.DeleteAdminPilotWhitelistParams) {
	if _, appErr := requirePlatformAdmin(c); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if err := h.svc.DeletePilotWhitelist(c.Request.Context(), h.actor(c, RolePlatformAdmin), params.ScopeType, params.ScopeId); err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeNoContent(c)
}

// ---- 审计日志 ----

// GetAdminAuditLogs 审计日志分页查询（仅平台管理员）。
func (h *Handler) GetAdminAuditLogs(c *gin.Context, params httpapi.GetAdminAuditLogsParams) {
	if _, appErr := requirePlatformAdmin(c); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	f := AuditFilter{ScopeType: params.ScopeType, ScopeID: params.ScopeId, Action: params.Action}
	if params.From != nil {
		v := params.From.UTC().Format(time.RFC3339Nano)
		f.From = &v
	}
	if params.To != nil {
		v := params.To.UTC().Format(time.RFC3339Nano)
		f.To = &v
	}
	rows, total, err := h.svc.ListAuditLogs(c.Request.Context(), f, toPage(page))
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writePage(c, AuditLogListDTO(rows), page, total)
}
