package user

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
)

// Handler 是 user 模块的 HTTP 处理器集合（由 internal/app 组合到 ServerInterface）。
// 授权判定统一以请求上下文中的会话 user_id + 数据库 role_grant 为权威：
//   - 平台管理接口：AuthorizePlatformAdmin（platform_admin 生效授权）
//   - 商户接口：ResolveMerchantAccess（merchant_owner / merchant_staff 生效授权）
//   - 顾客/认证接口：仅要求有效会话
//
// 归属字段（city_id/merchant_id/scope_id 等）只从路由参数与数据库授权解析，绝不信任请求体。
type Handler struct {
	svc Service
}

// NewHandler 构造 user HTTP 处理器。
func NewHandler(svc Service) *Handler {
	return &Handler{svc: svc}
}

func requireSession(c *gin.Context) (*httpapi.Session, *apperr.E) {
	sess, ok := httpapi.SessionFrom(c)
	if !ok || sess == nil || sess.UserID == "" {
		return nil, apperr.Unauthenticated("缺少认证令牌")
	}
	return sess, nil
}

// actorFrom 由会话与角色构造审计主体（角色仅作审计记录，授权判定始终查库）。
func actorFrom(c *gin.Context, sess *httpapi.Session, role string) Actor {
	if role == "" {
		if sess != nil && len(sess.Roles) > 0 {
			role = sess.Roles[0]
		} else {
			role = RoleCustomer
		}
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

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// ---- 认证与身份 ----

// PostAuthLogin 登录（POST /v1/auth/login，公开接口）。
// provider=password：账号密码登录（平台/商户账号）；provider=wechat_miniapp 或 mock：经渠道适配器换取 external_subject。
// 触发限流返回 429 RATE_LIMITED（details.retry_after_seconds）并附带 Retry-After 响应头。
func (h *Handler) PostAuthLogin(c *gin.Context) {
	var req httpapi.LoginRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	res, err := h.svc.Login(c.Request.Context(), LoginInput{
		Provider:  string(req.Provider),
		AppID:     derefStr(req.AppId),
		Code:      derefStr(req.Code),
		Username:  derefStr(req.Username),
		Password:  derefStr(req.Password),
		Phone:     derefStr(req.Phone),
		IP:        c.ClientIP(),
		RequestID: httpapi.RequestIDFrom(c),
	})
	if err != nil {
		var ae *apperr.E
		if errors.As(err, &ae) && ae != nil && ae.Code == apperr.CodeRateLimited && ae.Details != nil {
			if secs, ok := ae.Details["retry_after_seconds"].(int); ok && secs > 0 {
				c.Header("Retry-After", strconv.Itoa(secs))
			}
		}
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, LoginResponseDTO(*res))
}

// GetAuthMe 当前用户、角色与可用入口（GET /v1/auth/me）。
func (h *Handler) GetAuthMe(c *gin.Context) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	me, err := h.svc.GetAuthMe(c.Request.Context(), sess.UserID)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, AuthMeResponseDTO(*me))
}

// PostAuthLogout 退出登录（吊销当前会话，POST /v1/auth/logout）。
func (h *Handler) PostAuthLogout(c *gin.Context) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if err := h.svc.Logout(c.Request.Context(), sess.UserID, sess.TokenID); err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeNoContent(c)
}

// GetAuthIdentities 当前用户已绑定的登录方式（GET /v1/auth/identities）。
func (h *Handler) GetAuthIdentities(c *gin.Context) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	rows, err := h.svc.ListIdentities(c.Request.Context(), sess.UserID)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, UserIdentityListDTO(rows))
}

// DeleteAuthIdentity 解绑登录方式（DELETE /v1/auth/identities/{id}；至少保留一种）。
func (h *Handler) DeleteAuthIdentity(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	actor := actorFrom(c, sess, "")
	if err := h.svc.UnbindIdentity(c.Request.Context(), actor, sess.UserID, id); err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeNoContent(c)
}

// PostAuthBind 绑定跨平台身份（POST /v1/auth/bind，需登录且显式 confirm_merge=true）。
// provider=phone 使用请求给出的手机号；provider=wechat_miniapp/wechat_oa 先经渠道适配器用授权码换取
// 并验证 external_subject，再绑定到当前账号；已绑定到其他账号的身份不会自动合并（409）。
func (h *Handler) PostAuthBind(c *gin.Context) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.BindIdentityRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	confirm := req.ConfirmMerge != nil && *req.ConfirmMerge
	if !confirm {
		httpapi.WriteError(c, validationErr("绑定身份需用户显式确认", map[string]string{"confirm_merge": "必须为 true"}))
		return
	}
	provider := string(req.Provider)
	switch provider {
	case "phone":
		phone := strings.TrimSpace(derefStr(req.Phone))
		if phone == "" {
			httpapi.WriteError(c, validationErr("手机号不能为空", map[string]string{"phone": "必填"}))
			return
		}
		actor := actorFrom(c, sess, "")
		row, err := h.svc.BindIdentity(c.Request.Context(), actor, sess.UserID, BindInput{
			Provider:        provider,
			ExternalSubject: phone,
			ConfirmMerge:    true,
		})
		if err != nil {
			httpapi.WriteError(c, err)
			return
		}
		writeJSON(c, http.StatusOK, UserIdentityDTO(*row))
	case "wechat_miniapp", "wechat_oa":
		// 参数前置校验：绑定微信身份必须提供 app_id 与授权码。
		appID := strings.TrimSpace(derefStr(req.AppId))
		code := strings.TrimSpace(derefStr(req.Code))
		fields := map[string]string{}
		if appID == "" {
			fields["app_id"] = "必填"
		}
		if code == "" {
			fields["code"] = "必填"
		}
		if len(fields) > 0 {
			httpapi.WriteError(c, validationErr("绑定参数不完整", fields))
			return
		}
		// 先验证授权码换取 external_subject（不信任请求体直接传入的身份标识）。
		subject, err := h.svc.ExchangeLoginCode(c.Request.Context(), provider, appID, code)
		if err != nil {
			httpapi.WriteError(c, err)
			return
		}
		actor := actorFrom(c, sess, "")
		row, err := h.svc.BindIdentity(c.Request.Context(), actor, sess.UserID, BindInput{
			Provider:        provider,
			AppID:           appID,
			ExternalSubject: subject,
			ConfirmMerge:    true,
		})
		if err != nil {
			httpapi.WriteError(c, err)
			return
		}
		writeJSON(c, http.StatusOK, UserIdentityDTO(*row))
	default:
		httpapi.WriteError(c, validationErr("不支持的身份提供方", map[string]string{"provider": "仅支持 phone/wechat_miniapp/wechat_oa"}))
	}
}

// ---- 顾客关注 ----

// GetUsersMeFollows 当前用户关注的商户列表（GET /v1/users/me/follows）。
func (h *Handler) GetUsersMeFollows(c *gin.Context, params httpapi.GetUsersMeFollowsParams) {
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
	rows, total, err := h.svc.ListFollows(c.Request.Context(), sess.UserID, Page{Page: page.Page, PageSize: page.PageSize})
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writePage(c, MerchantSummaryListDTO(rows), page, total)
}

// PostMerchantFollow 关注商户（POST /v1/merchants/{id}/follow）。
func (h *Handler) PostMerchantFollow(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	actor := actorFrom(c, sess, RoleCustomer)
	if err := h.svc.FollowMerchant(c.Request.Context(), actor, sess.UserID, id); err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, httpapi.FollowState{Following: true, MerchantId: id})
}

// DeleteMerchantFollow 取消关注商户（DELETE /v1/merchants/{id}/follow）。
func (h *Handler) DeleteMerchantFollow(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	actor := actorFrom(c, sess, RoleCustomer)
	if err := h.svc.UnfollowMerchant(c.Request.Context(), actor, sess.UserID, id); err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeNoContent(c)
}

// ---- 商户资料与员工 ----

// GetMerchantProfile 当前用户所属商户资料（GET /v1/merchant/profile）。
func (h *Handler) GetMerchantProfile(c *gin.Context) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	m, err := h.svc.GetMerchantProfile(c.Request.Context(), sess.UserID)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, MerchantDTOFromRef(*m))
}

// 商户资料中禁止通过 PATCH 修改的归属/状态字段（归属仅由平台运营的绑定/转移接口变更）。
var forbiddenMerchantPatchKeys = []string{
	"id", "platform_id", "city_id", "owner_user_id", "agent_id", "status", "created_at", "updated_at",
}

// PatchMerchantProfile 修改商户资料（PATCH /v1/merchant/profile；仅 merchant_owner）。
func (h *Handler) PatchMerchantProfile(c *gin.Context) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	body, appErr := httpapi.BindObjectBody(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	for _, key := range forbiddenMerchantPatchKeys {
		if body.Has(key) {
			httpapi.WriteError(c, validationErr("不允许修改商户归属或状态字段", map[string]string{key: "该字段不可通过资料接口修改"}))
			return
		}
	}
	patch, appErr := merchantPatchFromBody(body)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if !patch.SetName && !patch.SetCategory && !patch.SetDescription && !patch.SetAddress && !patch.SetPhone && !patch.SetLat && !patch.SetLng {
		httpapi.WriteError(c, validationErr("至少提供一个可修改的资料字段", map[string]string{}))
		return
	}
	actor := actorFrom(c, sess, "")
	m, err := h.svc.UpdateMerchantProfile(c.Request.Context(), actor, sess.UserID, patch)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, MerchantDTOFromRef(*m))
}

func merchantPatchFromBody(body *httpapi.ObjectBody) (MerchantProfilePatch, *apperr.E) {
	var p MerchantProfilePatch
	var appErr *apperr.E
	if v, ok, e := body.Str("name"); e != nil {
		return p, e
	} else if ok {
		p.SetName = true
		if v == nil {
			// name 必填：显式 null 视为校验失败。
			return p, validationErr("name 不能为空", map[string]string{"name": "不能为空"})
		}
		p.Name = *v
	}
	if v, ok, e := body.Str("category"); e != nil {
		return p, e
	} else if ok {
		p.SetCategory = true
		p.Category = v
	}
	if v, ok, e := body.Str("description"); e != nil {
		return p, e
	} else if ok {
		p.SetDescription = true
		p.Description = v
	}
	if v, ok, e := body.Str("address"); e != nil {
		return p, e
	} else if ok {
		p.SetAddress = true
		p.Address = v
	}
	if v, ok, e := body.Str("phone"); e != nil {
		return p, e
	} else if ok {
		p.SetPhone = true
		p.Phone = v
	}
	if v, ok, e := body.Float("lat"); e != nil {
		return p, e
	} else if ok {
		p.SetLat = true
		p.Lat = v
	}
	if v, ok, e := body.Float("lng"); e != nil {
		return p, e
	} else if ok {
		p.SetLng = true
		p.Lng = v
	}
	return p, appErr
}

// GetMerchantStaff 当前商户生效的员工授权列表（GET /v1/merchant/staff）。
func (h *Handler) GetMerchantStaff(c *gin.Context) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	rows, err := h.svc.ListMerchantStaff(c.Request.Context(), sess.UserID)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, RoleGrantListDTO(rows))
}

// PostMerchantStaff 新增员工授权（POST /v1/merchant/staff；仅 merchant_owner）。
// 请求体为自由对象：{user_id?, phone?, role?("merchant_staff"), permissions?: string[], reason?}。
func (h *Handler) PostMerchantStaff(c *gin.Context) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	body, appErr := httpapi.BindObjectBody(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	in := StaffInput{}
	if v, ok, e := body.Str("user_id"); e != nil {
		httpapi.WriteError(c, e)
		return
	} else if ok && v != nil {
		in.UserID = *v
	}
	if v, ok, e := body.Str("phone"); e != nil {
		httpapi.WriteError(c, e)
		return
	} else if ok && v != nil {
		in.Phone = *v
	}
	if v, ok, e := body.Str("role"); e != nil {
		httpapi.WriteError(c, e)
		return
	} else if ok && v != nil {
		in.Role = *v
	}
	if perms, ok, e := body.StrSlice("permissions"); e != nil {
		httpapi.WriteError(c, e)
		return
	} else if ok {
		in.Permissions = perms
		in.PermissionsSet = true
	}
	if v, ok, e := body.Str("reason"); e != nil {
		httpapi.WriteError(c, e)
		return
	} else if ok && v != nil {
		in.Reason = *v
	}
	actor := actorFrom(c, sess, "")
	g, err := h.svc.AddMerchantStaff(c.Request.Context(), actor, sess.UserID, in)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, RoleGrantDTO(*g))
}

// PatchMerchantStaff 修改员工授权权限（PATCH /v1/merchant/staff/{id}；仅 merchant_owner）。
// 请求体为自由对象：{permissions: string[], reason?}；角色/范围不可通过该接口修改。
func (h *Handler) PatchMerchantStaff(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	body, appErr := httpapi.BindObjectBody(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	for _, key := range []string{"id", "user_id", "role", "scope_type", "scope_id", "status"} {
		if body.Has(key) {
			httpapi.WriteError(c, validationErr("不允许通过该接口修改授权归属字段", map[string]string{key: "该字段不可修改"}))
			return
		}
	}
	var p StaffPatch
	if perms, ok, e := body.StrSlice("permissions"); e != nil {
		httpapi.WriteError(c, e)
		return
	} else if ok {
		p.Permissions = perms
		p.PermissionsSet = true
	}
	if v, ok, e := body.Str("reason"); e != nil {
		httpapi.WriteError(c, e)
		return
	} else if ok && v != nil {
		p.Reason = *v
	}
	actor := actorFrom(c, sess, "")
	g, err := h.svc.UpdateMerchantStaff(c.Request.Context(), actor, sess.UserID, id, p)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, RoleGrantDTO(*g))
}

// DeleteMerchantStaff 撤销员工授权（DELETE /v1/merchant/staff/{id}；仅 merchant_owner）。
func (h *Handler) DeleteMerchantStaff(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	actor := actorFrom(c, sess, "")
	if err := h.svc.RemoveMerchantStaff(c.Request.Context(), actor, sess.UserID, id); err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeNoContent(c)
}

// ---- 平台管理：用户 ----

func (h *Handler) requirePlatformAdmin(c *gin.Context) (*httpapi.Session, *apperr.E) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		return nil, appErr
	}
	if err := h.svc.AuthorizePlatformAdmin(c.Request.Context(), sess.UserID); err != nil {
		return nil, apperr.From(err)
	}
	return sess, nil
}

// GetAdminUsers 用户分页检索（GET /v1/admin/users?q=；仅平台管理员）。
func (h *Handler) GetAdminUsers(c *gin.Context, params httpapi.GetAdminUsersParams) {
	if _, appErr := h.requirePlatformAdmin(c); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	rows, total, err := h.svc.ListUsers(c.Request.Context(), derefStr(params.Q), Page{Page: page.Page, PageSize: page.PageSize})
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writePage(c, UserSummaryListDTO(rows), page, total)
}

// PostAdminUserFreeze 冻结用户并立即吊销其会话（POST /v1/admin/users/{id}/freeze）。
func (h *Handler) PostAdminUserFreeze(c *gin.Context, id string) {
	sess, appErr := h.requirePlatformAdmin(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.ReasonRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	actor := actorFrom(c, sess, RolePlatformAdmin)
	u, err := h.svc.FreezeUser(c.Request.Context(), actor, id, req.Reason)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, UserSummaryDTO(*u))
}

// PostAdminUserUnfreeze 解冻用户（POST /v1/admin/users/{id}/unfreeze）。
func (h *Handler) PostAdminUserUnfreeze(c *gin.Context, id string) {
	sess, appErr := h.requirePlatformAdmin(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	actor := actorFrom(c, sess, RolePlatformAdmin)
	u, err := h.svc.UnfreezeUser(c.Request.Context(), actor, id)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, UserSummaryDTO(*u))
}

// PostAdminUserGrant 为指定用户授予角色（POST /v1/admin/users/{id}/grant；路径 id 即 user_id）。
func (h *Handler) PostAdminUserGrant(c *gin.Context, id string) {
	sess, appErr := h.requirePlatformAdmin(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	body, appErr := httpapi.BindObjectBody(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if v, ok, e := body.Str("user_id"); e != nil {
		httpapi.WriteError(c, e)
		return
	} else if ok && v != nil && strings.TrimSpace(*v) != "" && strings.TrimSpace(*v) != id {
		httpapi.WriteError(c, validationErr("请求体 user_id 与路径不一致", map[string]string{"user_id": "必须与路径参数 id 一致"}))
		return
	}
	in, appErr := grantInputFromBody(body)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	actor := actorFrom(c, sess, RolePlatformAdmin)
	g, err := h.svc.GrantRole(c.Request.Context(), actor, id, in)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, RoleGrantDTO(*g))
}

// GetAdminRoleGrants 角色授权分页列表（GET /v1/admin/role-grants）。
func (h *Handler) GetAdminRoleGrants(c *gin.Context, params httpapi.GetAdminRoleGrantsParams) {
	if _, appErr := h.requirePlatformAdmin(c); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	f := RoleGrantFilter{UserID: params.UserId, ScopeType: params.ScopeType}
	rows, total, err := h.svc.ListRoleGrants(c.Request.Context(), f, Page{Page: page.Page, PageSize: page.PageSize})
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writePage(c, RoleGrantListDTO(rows), page, total)
}

func grantInputFromBody(body *httpapi.ObjectBody) (GrantInput, *apperr.E) {
	var in GrantInput
	role, ok, e := body.Str("role")
	if e != nil {
		return in, e
	}
	if !ok || role == nil {
		return in, validationErr("role 必填", map[string]string{"role": "必填"})
	}
	in.Role = *role
	scopeType, ok, e := body.Str("scope_type")
	if e != nil {
		return in, e
	}
	if !ok || scopeType == nil {
		return in, validationErr("scope_type 必填", map[string]string{"scope_type": "必填"})
	}
	in.ScopeType = *scopeType
	if v, ok, e := body.Str("scope_id"); e != nil {
		return in, e
	} else if ok && v != nil {
		in.ScopeID = *v
	}
	if v, ok, e := body.Str("reason"); e != nil {
		return in, e
	} else if ok && v != nil {
		in.Reason = *v
	}
	return in, nil
}

// PostAdminRoleGrants 授予角色（POST /v1/admin/role-grants）。
func (h *Handler) PostAdminRoleGrants(c *gin.Context) {
	sess, appErr := h.requirePlatformAdmin(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	body, appErr := httpapi.BindObjectBody(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	userID, ok, e := body.Str("user_id")
	if e != nil {
		httpapi.WriteError(c, e)
		return
	}
	if !ok || userID == nil || strings.TrimSpace(*userID) == "" {
		httpapi.WriteError(c, validationErr("user_id 必填", map[string]string{"user_id": "必填"}))
		return
	}
	in, appErr := grantInputFromBody(body)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	actor := actorFrom(c, sess, RolePlatformAdmin)
	g, err := h.svc.GrantRole(c.Request.Context(), actor, strings.TrimSpace(*userID), in)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusCreated, RoleGrantDTO(*g))
}

// PostAdminRoleGrantRevoke 撤销角色授权（POST /v1/admin/role-grants/{id}/revoke）。
func (h *Handler) PostAdminRoleGrantRevoke(c *gin.Context, id string) {
	sess, appErr := h.requirePlatformAdmin(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.ReasonRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	actor := actorFrom(c, sess, RolePlatformAdmin)
	g, err := h.svc.RevokeRoleGrant(c.Request.Context(), actor, id, req.Reason)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, RoleGrantDTO(*g))
}
