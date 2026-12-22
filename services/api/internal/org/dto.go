package org

import (
	"encoding/json"
	"time"

	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
)

// 本文件负责 org 模块领域模型 → OpenAPI 生成类型（httpapi.*）的 DTO 转换。

// CityDTO 转换城市。
func CityDTO(c City) httpapi.City {
	return httpapi.City{
		Id:        c.ID,
		Code:      c.Code,
		Name:      c.Name,
		Timezone:  c.Timezone,
		Status:    httpapi.CityStatus(c.Status),
		CreatedAt: timePtr(c.CreatedAt),
		UpdatedAt: timePtr(c.UpdatedAt),
	}
}

// CityListDTO 转换城市列表（保证非 nil 切片）。
func CityListDTO(rows []City) []httpapi.City {
	out := make([]httpapi.City, 0, len(rows))
	for _, r := range rows {
		out = append(out, CityDTO(r))
	}
	return out
}

// MerchantDTO 转换商户。
func MerchantDTO(m Merchant) httpapi.Merchant {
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

// MerchantListDTO 转换商户列表。
func MerchantListDTO(rows []Merchant) []httpapi.Merchant {
	out := make([]httpapi.Merchant, 0, len(rows))
	for _, r := range rows {
		out = append(out, MerchantDTO(r))
	}
	return out
}

// MerchantSummaryDTO 转换商户摘要。
func MerchantSummaryDTO(m Merchant) httpapi.MerchantSummary {
	return httpapi.MerchantSummary{
		Id:       m.ID,
		Name:     m.Name,
		Category: m.Category,
		Address:  m.Address,
		CityId:   strPtr(m.CityID),
	}
}

// MerchantPublicDTO 转换公开商户信息（公开接口无会话，Following 为空）。
func MerchantPublicDTO(m Merchant) httpapi.MerchantPublic {
	return httpapi.MerchantPublic{
		Id:          m.ID,
		Name:        m.Name,
		Category:    m.Category,
		Description: m.Description,
		Address:     m.Address,
		Lat:         m.Lat,
		Lng:         m.Lng,
		CityId:      strPtr(m.CityID),
	}
}

// AgentDTO 转换代理及其有效授权城市。
func AgentDTO(v AgentView) httpapi.Agent {
	ids := v.CityIDs
	if ids == nil {
		ids = []string{}
	}
	return httpapi.Agent{
		Id:           v.ID,
		UserId:       v.UserID,
		Name:         v.Name,
		Status:       httpapi.AgentStatus(v.Status),
		ContactName:  v.ContactName,
		ContactPhone: v.ContactPhone,
		CityIds:      &ids,
		CreatedAt:    timePtr(v.CreatedAt),
		UpdatedAt:    timePtr(v.UpdatedAt),
	}
}

// AgentListDTO 转换代理列表。
func AgentListDTO(rows []AgentView) []httpapi.Agent {
	out := make([]httpapi.Agent, 0, len(rows))
	for _, r := range rows {
		out = append(out, AgentDTO(r))
	}
	return out
}

// apiScopeFromDB 将 DB 范围名映射为 API 范围名（platform → global）。
func apiScopeFromDB(dbScope string) string {
	if dbScope == ScopePlatform {
		return "global"
	}
	return dbScope
}

// FeatureFlagDTO 转换功能开关。
func FeatureFlagDTO(f FeatureFlag) httpapi.FeatureFlag {
	dto := httpapi.FeatureFlag{
		Id:         f.ID,
		ScopeType:  httpapi.FeatureFlagScopeType(apiScopeFromDB(f.ScopeType)),
		FeatureKey: httpapi.FeatureKey(f.FeatureKey),
		Enabled:    f.Enabled,
		Version:    f.ConfigVersion,
		UpdatedBy:  f.UpdatedBy,
		CreatedAt:  timePtr(f.CreatedAt),
		UpdatedAt:  timePtr(f.UpdatedAt),
	}
	if f.ScopeID != "" {
		sid := f.ScopeID
		dto.ScopeId = &sid
	}
	dto.ValueJson = parseJSONObjectPtr(f.ConfigJSON)
	return dto
}

// FeatureFlagListDTO 转换功能开关列表。
func FeatureFlagListDTO(rows []FeatureFlag) []httpapi.FeatureFlag {
	out := make([]httpapi.FeatureFlag, 0, len(rows))
	for _, r := range rows {
		out = append(out, FeatureFlagDTO(r))
	}
	return out
}

// FeatureFlagHistoryDTO 转换开关历史。
func FeatureFlagHistoryDTO(h FeatureFlagHistory) httpapi.FeatureFlagHistory {
	dto := httpapi.FeatureFlagHistory{
		Id:            h.ID,
		FeatureFlagId: strPtr(h.FlagID),
		ScopeType:     strPtr(apiScopeFromDB(h.ScopeType)),
		FeatureKey:    httpapi.FeatureKey(h.FeatureKey),
		Action:        httpapi.FeatureFlagHistoryAction(h.Action),
		Version:       h.ConfigVersion,
		ChangedBy:     h.ActorID,
		OldValue:      parseJSONObjectPtr(h.BeforeJSON),
		NewValue:      parseJSONObjectPtr(h.AfterJSON),
		Reason:        h.Reason,
		CreatedAt:     timePtr(h.CreatedAt),
		UpdatedAt:     timePtr(h.UpdatedAt),
	}
	if h.ScopeID != "" {
		sid := h.ScopeID
		dto.ScopeId = &sid
	}
	return dto
}

// FeatureFlagHistoryListDTO 转换开关历史列表。
func FeatureFlagHistoryListDTO(rows []FeatureFlagHistory) []httpapi.FeatureFlagHistory {
	out := make([]httpapi.FeatureFlagHistory, 0, len(rows))
	for _, r := range rows {
		out = append(out, FeatureFlagHistoryDTO(r))
	}
	return out
}

// PilotWhitelistEntryDTO 转换白名单条目。
func PilotWhitelistEntryDTO(p PilotWhitelist) httpapi.PilotWhitelistEntry {
	return httpapi.PilotWhitelistEntry{
		Id:        p.ID,
		ScopeType: httpapi.PilotWhitelistEntryScopeType(p.ScopeType),
		ScopeId:   p.ScopeID,
		Enabled:   p.Enabled,
		ExpiresAt: p.ExpiresAt,
		Note:      p.Note,
		AddedBy:   p.AddedBy,
		CreatedAt: timePtr(p.CreatedAt),
		UpdatedAt: timePtr(p.UpdatedAt),
	}
}

// PilotWhitelistListDTO 转换白名单列表。
func PilotWhitelistListDTO(rows []PilotWhitelist) []httpapi.PilotWhitelistEntry {
	out := make([]httpapi.PilotWhitelistEntry, 0, len(rows))
	for _, r := range rows {
		out = append(out, PilotWhitelistEntryDTO(r))
	}
	return out
}

// AuditLogDTO 转换审计日志。
func AuditLogDTO(r AuditLogRow) httpapi.AuditLog {
	actor := ""
	if r.ActorID != nil {
		actor = *r.ActorID
	}
	return httpapi.AuditLog{
		Id:         r.ID,
		ActorId:    actor,
		ActorRole:  r.ActorRole,
		ScopeType:  r.ScopeType,
		ScopeId:    r.ScopeID,
		Action:     r.Action,
		TargetType: r.TargetType,
		TargetId:   r.TargetID,
		BeforeJson: parseJSONObjectPtr(r.BeforeJSON),
		AfterJson:  parseJSONObjectPtr(r.AfterJSON),
		RequestId:  r.RequestID,
		Ip:         r.IP,
		CreatedAt:  r.CreatedAt,
		UpdatedAt:  timePtr(r.UpdatedAt),
	}
}

// AuditLogListDTO 转换审计日志列表。
func AuditLogListDTO(rows []AuditLogRow) []httpapi.AuditLog {
	out := make([]httpapi.AuditLog, 0, len(rows))
	for _, r := range rows {
		out = append(out, AuditLogDTO(r))
	}
	return out
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	v := t.UTC()
	return &v
}

func parseJSONObjectPtr(raw []byte) *map[string]any {
	if len(raw) == 0 {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		return nil
	}
	return &m
}
