package user

import (
	"encoding/json"
	"time"

	"github.com/oapi-codegen/nullable"

	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
)

// nullableWithValue 包装 oapi-codegen nullable.Nullable 的「有值」构造。
func nullableWithValue[T any](v T) nullable.Nullable[T] {
	return nullable.NewNullableWithValue(v)
}

// nullableNull 构造 httpapi.MerchantContext 的显式 null 值。
func nullableNull() nullable.Nullable[httpapi.MerchantContext] {
	return nullable.NewNullNullable[httpapi.MerchantContext]()
}

// 本文件负责 user 模块领域模型 → OpenAPI 生成类型（httpapi.*）的 DTO 转换。

// UserSummaryDTO 转换用户摘要（手机号仅返回脱敏值，绝不返回明文）。
func UserSummaryDTO(u User) httpapi.UserSummary {
	return httpapi.UserSummary{
		Id:          u.ID,
		Status:      httpapi.UserSummaryStatus(u.Status),
		Nickname:    displayNickname(u),
		AvatarUrl:   u.AvatarURL,
		PhoneMasked: phoneMasked(u.Phone),
		CreatedAt:   timePtr(u.CreatedAt),
		UpdatedAt:   timePtr(u.UpdatedAt),
	}
}

// UserSummaryListDTO 转换用户摘要列表（保证非 nil 切片）。
func UserSummaryListDTO(rows []User) []httpapi.UserSummary {
	out := make([]httpapi.UserSummary, 0, len(rows))
	for _, r := range rows {
		out = append(out, UserSummaryDTO(r))
	}
	return out
}

// displayNickname 优先 nickname，其次 display_name；均为空返回 nil。
func displayNickname(u User) *string {
	if u.Nickname != nil && *u.Nickname != "" {
		v := *u.Nickname
		return &v
	}
	if u.DisplayName != nil && *u.DisplayName != "" {
		v := *u.DisplayName
		return &v
	}
	return nil
}

// phoneMasked 将手机号脱敏为「保留首尾」形式；空值返回 nil。
func phoneMasked(phone *string) *string {
	if phone == nil {
		return nil
	}
	r := []rune(trimSpace(*phone))
	if len(r) == 0 {
		return nil
	}
	var masked string
	switch {
	case len(r) >= 7:
		masked = string(r[:3]) + "****" + string(r[len(r)-3:])
	case len(r) >= 3:
		masked = string(r[:1]) + "****" + string(r[len(r)-1:])
	default:
		masked = "****"
	}
	return &masked
}

// UserIdentityDTO 转换用户身份；ProviderUid 对应 external_subject。
func UserIdentityDTO(row UserIdentity) httpapi.UserIdentity {
	var appID *string
	if row.AppID != "" {
		v := row.AppID
		appID = &v
	}
	return httpapi.UserIdentity{
		Id:          row.ID,
		UserId:      row.UserID,
		Provider:    httpapi.UserIdentityProvider(row.Provider),
		ProviderUid: row.ExternalSubject,
		AppId:       appID,
		BoundAt:     timePtr(row.CreatedAt),
		CreatedAt:   timePtr(row.CreatedAt),
		UpdatedAt:   timePtr(row.UpdatedAt),
	}
}

// UserIdentityListDTO 转换用户身份列表（保证非 nil 切片）。
func UserIdentityListDTO(rows []UserIdentity) []httpapi.UserIdentity {
	out := make([]httpapi.UserIdentity, 0, len(rows))
	for _, r := range rows {
		out = append(out, UserIdentityDTO(r))
	}
	return out
}

// RoleGrantDTO 转换角色授权；platform 范围时 scope_id 在 API 层省略。
func RoleGrantDTO(g RoleGrant) httpapi.RoleGrant {
	var scopeID *string
	if g.ScopeType != ScopePlatform && g.ScopeID != "" {
		v := g.ScopeID
		scopeID = &v
	}
	return httpapi.RoleGrant{
		Id:        g.ID,
		UserId:    g.UserID,
		Role:      httpapi.UserRole(g.Role),
		ScopeType: httpapi.RoleGrantScopeType(g.ScopeType),
		ScopeId:   scopeID,
		Status:    httpapi.RoleGrantStatus(g.Status),
		Reason:    g.Reason,
		GrantedBy: g.GrantedBy,
		RevokedBy: g.RevokedBy,
		RevokedAt: timePtrPtr(g.RevokedAt),
		CreatedAt: timePtr(g.CreatedAt),
		UpdatedAt: timePtr(g.UpdatedAt),
	}
}

// RoleGrantListDTO 转换角色授权列表（保证非 nil 切片）。
func RoleGrantListDTO(rows []RoleGrant) []httpapi.RoleGrant {
	out := make([]httpapi.RoleGrant, 0, len(rows))
	for _, r := range rows {
		out = append(out, RoleGrantDTO(r))
	}
	return out
}

// MerchantDTOFromRef 将 merchant 只读投影转换为完整商户 DTO（/v1/merchant/profile）。
func MerchantDTOFromRef(m MerchantRef) httpapi.Merchant {
	return httpapi.Merchant{
		Id:          m.ID,
		CityId:      m.CityID,
		Name:        m.Name,
		Category:    m.Category,
		Description: m.Description,
		Address:     m.Address,
		Lat:         m.Lat,
		Lng:         m.Lng,
		Phone:       m.Phone,
		AgentId:     m.AgentID,
		OwnerUserId: m.OwnerUserID,
		Status:      httpapi.MerchantStatus(m.Status),
		CreatedAt:   timePtr(m.CreatedAt),
		UpdatedAt:   timePtr(m.UpdatedAt),
	}
}

// MerchantSummaryDTOFromRef 将 merchant 只读投影转换为列表摘要（/v1/users/me/follows）。
func MerchantSummaryDTOFromRef(m MerchantRef) httpapi.MerchantSummary {
	cityID := m.CityID
	return httpapi.MerchantSummary{
		Id:       m.ID,
		Name:     m.Name,
		Category: m.Category,
		Address:  m.Address,
		CityId:   &cityID,
	}
}

// MerchantSummaryListDTO 转换商户摘要列表（保证非 nil 切片）。
func MerchantSummaryListDTO(rows []MerchantRef) []httpapi.MerchantSummary {
	out := make([]httpapi.MerchantSummary, 0, len(rows))
	for _, r := range rows {
		out = append(out, MerchantSummaryDTOFromRef(r))
	}
	return out
}

// AuthMeResponseDTO 组装 /v1/auth/me 响应。
func AuthMeResponseDTO(me AuthMe) httpapi.AuthMeResponse {
	roles := make([]httpapi.AuthMeResponseRoles, 0, len(me.Roles))
	for _, r := range me.Roles {
		roles = append(roles, httpapi.AuthMeResponseRoles(r))
	}
	resp := httpapi.AuthMeResponse{
		User:  UserSummaryDTO(me.User),
		Roles: roles,
	}
	resp.Permissions, resp.MerchantContext = authMeExtras(me)
	return resp
}

// authMeExtras 转换权限点与商户上下文（/v1/auth/me 与 /v1/auth/login 共用）。
func authMeExtras(me AuthMe) (*[]string, nullable.Nullable[httpapi.MerchantContext]) {
	var permsPtr *[]string
	var mc nullable.Nullable[httpapi.MerchantContext]
	if len(me.Permissions) > 0 {
		perms := append([]string(nil), me.Permissions...)
		permsPtr = &perms
	}
	if me.MerchantContext != nil {
		v := httpapi.MerchantContext{
			MerchantId:   me.MerchantContext.MerchantID,
			MerchantName: strPtr(me.MerchantContext.MerchantName),
			Role:         httpapi.MerchantContextRole(me.MerchantContext.Role),
		}
		if me.MerchantContext.Permissions != nil {
			mcPerms := append([]string(nil), me.MerchantContext.Permissions...)
			v.Permissions = &mcPerms
		}
		mc = nullableWithValue(v)
	} else {
		mc = nullableNull()
	}
	return permsPtr, mc
}

// LoginResponseDTO 组装 /v1/auth/login 响应（access_token 明文仅此处返回一次）。
func LoginResponseDTO(res LoginResult) httpapi.LoginResponse {
	roles := make([]httpapi.LoginResponseRoles, 0, len(res.Me.Roles))
	for _, r := range res.Me.Roles {
		roles = append(roles, httpapi.LoginResponseRoles(r))
	}
	_, mc := authMeExtras(res.Me)
	return httpapi.LoginResponse{
		AccessToken:     res.AccessToken,
		ExpiresAt:       res.ExpiresAt.UTC(),
		MerchantContext: mc,
		Roles:           roles,
		User:            UserSummaryDTO(res.Me.User),
	}
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	v := t.UTC()
	return &v
}

func timePtrPtr(t *time.Time) *time.Time {
	if t == nil || t.IsZero() {
		return nil
	}
	v := t.UTC()
	return &v
}

// permissionsJSON 将权限点列表序列化为 permissions_json 列值；空列表返回 nil（SQL NULL）。
func permissionsJSON(perms []string) []byte {
	if len(perms) == 0 {
		return nil
	}
	raw, err := json.Marshal(perms)
	if err != nil {
		return nil
	}
	return raw
}

// parsePermissions 解析 permissions_json；NULL/非法/非字符串数组返回 nil。
func parsePermissions(raw []byte) []string {
	if len(raw) == 0 {
		return nil
	}
	var out []string
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil
	}
	if out == nil {
		return nil
	}
	return out
}

func strPtr(s string) *string { return &s }
