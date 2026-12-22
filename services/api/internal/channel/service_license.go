package channel

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/audit"
)

// LicenseInput 是授予内容使用范围的输入。
type LicenseInput struct {
	LicenseeType string
	LicenseeID   string
	Scope        string
	ExpiresAt    *time.Time
}

func validLicenseScope(scope string) bool {
	switch scope {
	case LicenseScopeCityPool, LicenseScopeChannelDistribution, LicenseScopeInternal:
		return true
	default:
		return false
	}
}

func validLicenseeType(t string) bool {
	switch t {
	case LicenseeTypeCityAgent, LicenseeTypeCityOperator, LicenseeTypeMerchant:
		return true
	default:
		return false
	}
}

func licenseAllowedScopes(raw []byte) []string {
	if len(raw) == 0 {
		return nil
	}
	m := parseJSONMap(raw)
	if m == nil {
		// 兼容直接存 JSON 数组的形态。
		var arr []string
		if err := jsonUnmarshal(raw, &arr); err == nil {
			return arr
		}
		return nil
	}
	scopes, _ := m["scopes"].([]any)
	out := make([]string, 0, len(scopes))
	for _, s := range scopes {
		if str, ok := s.(string); ok {
			out = append(out, str)
		}
	}
	return out
}

func licensePrimaryScope(raw []byte) string {
	scopes := licenseAllowedScopes(raw)
	if len(scopes) > 0 {
		return scopes[0]
	}
	return ""
}

func licenseScopeMatches(raw []byte, scope string) bool {
	for _, s := range licenseAllowedScopes(raw) {
		if s == scope {
			return true
		}
	}
	return false
}

// CreateContentLicense 授予内容使用范围（商户/平台）。
func (s *Service) CreateContentLicense(ctx context.Context, caller *Caller, actor Actor, contentID string, in LicenseInput) (*ContentLicenseRow, *apperr.E) {
	contentID = strings.TrimSpace(contentID)
	if contentID == "" {
		return nil, apperr.Validation("content_id 不能为空")
	}
	content, err := s.repo.GetContentByID(ctx, contentID)
	if err != nil {
		return nil, dbErr(err)
	}
	if content == nil || content.DeletedAt != nil {
		return nil, apperr.NotFound("内容不存在")
	}
	allowed := false
	if caller != nil {
		if caller.PlatformAdmin {
			allowed = true
		} else if caller.Merchant != nil && caller.Merchant.MerchantID == content.MerchantID && hasContentPermission(caller.Merchant) {
			allowed = true
		}
	}
	if !allowed {
		return nil, apperr.Forbidden("没有操作权限")
	}
	licenseeType := strings.TrimSpace(in.LicenseeType)
	licenseeID := strings.TrimSpace(in.LicenseeID)
	scope := strings.TrimSpace(in.Scope)
	if !validLicenseeType(licenseeType) {
		return nil, apperr.Validation("licensee_type 非法")
	}
	if licenseeID == "" {
		return nil, apperr.Validation("licensee_id 不能为空")
	}
	if !validLicenseScope(scope) {
		return nil, apperr.Validation("scope 非法")
	}
	now := s.now()
	if in.ExpiresAt != nil && !in.ExpiresAt.After(now) {
		return nil, apperr.Validation("expires_at 必须晚于当前时间")
	}
	switch licenseeType {
	case LicenseeTypeCityAgent, LicenseeTypeCityOperator:
		city, err := s.repo.GetCityByID(ctx, licenseeID)
		if err != nil {
			return nil, dbErr(err)
		}
		if city == nil || city.Status != "active" {
			return nil, apperr.NotFound("被授权城市不存在")
		}
	case LicenseeTypeMerchant:
		m, err := s.repo.GetMerchantByID(ctx, licenseeID)
		if err != nil {
			return nil, dbErr(err)
		}
		if m == nil || m.Status != "active" {
			return nil, apperr.NotFound("被授权商户不存在")
		}
	}
	if err := s.repo.ExpireOverdueLicenses(ctx, now); err != nil {
		return nil, dbErr(err)
	}
	dup, err := s.repo.FindDuplicateActiveLicense(ctx, contentID, licenseeType, licenseeID, scope, now)
	if err != nil {
		return nil, dbErr(err)
	}
	if dup != nil {
		return nil, apperr.Conflict("该内容对同一被授权方已存在有效授权")
	}
	scopeObj := map[string]any{"scopes": []string{scope}, "channels": []string{}}
	if in.ExpiresAt != nil {
		scopeObj["expires_at"] = in.ExpiresAt.UTC().Format(time.RFC3339)
	} else {
		scopeObj["expires_at"] = nil
	}
	row := &ContentLicenseRow{
		ID: newID(), ContentID: contentID,
		LicensorType: LicensorTypeMerchant, LicensorID: content.MerchantID,
		LicenseeType: licenseeType, LicenseeID: licenseeID,
		AllowedScopeJSON: marshalJSON(scopeObj), Status: LicenseStatusActive,
		ExpiresAt: timePtrIf(in.ExpiresAt), CreatedBy: nilIfEmpty(actor.UserID),
		CreatedAt: now, UpdatedAt: now, ContentMerchantID: content.MerchantID,
	}
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		if err := s.repo.InsertContentLicense(ctx, row); err != nil {
			return err
		}
		ev := actor.event(OwnerTypeMerchant, content.MerchantID, "content_license.create", "content_license", row.ID, nil, map[string]any{
			"content_id": contentID, "licensee_type": licenseeType, "licensee_id": licenseeID,
			"scope": scope, "status": LicenseStatusActive, "expires_at": row.ExpiresAt,
		})
		return audit.Record(ctx, tx, ev)
	})
	if txErr != nil {
		return nil, dbErr(txErr)
	}
	return row, nil
}

// ListContentLicenses 按调用者授权范围列出内容授权。
func (s *Service) ListContentLicenses(ctx context.Context, caller *Caller, page Page) ([]ContentLicenseRow, int64, *apperr.E) {
	if caller == nil {
		return nil, 0, apperr.Forbidden("没有操作权限")
	}
	now := s.now()
	if err := s.repo.ExpireOverdueLicenses(ctx, now); err != nil {
		return nil, 0, dbErr(err)
	}
	f := ContentLicenseFilter{Offset: page.Offset(), Limit: page.Limit()}
	switch {
	case caller.PlatformAdmin:
		f.AllowAll = true
	case caller.Merchant != nil:
		f.MerchantID = caller.Merchant.MerchantID
	case caller.City != nil:
		f.CityIDs = append([]string{}, caller.CityIDs...)
	default:
		return nil, 0, apperr.Forbidden("没有操作权限")
	}
	rows, total, err := s.repo.ListContentLicenses(ctx, f)
	if err != nil {
		return nil, 0, dbErr(err)
	}
	return rows, total, nil
}

// RevokeContentLicense 撤回内容授权：未发布任务自动 withdrawn；已发布任务仅标记撤回通知不改状态。
func (s *Service) RevokeContentLicense(ctx context.Context, caller *Caller, actor Actor, id string) (*ContentLicenseRow, *apperr.E) {
	now := s.now()
	if err := s.repo.ExpireOverdueLicenses(ctx, now); err != nil {
		return nil, dbErr(err)
	}
	row, err := s.repo.GetContentLicenseByID(ctx, id)
	if err != nil {
		return nil, dbErr(err)
	}
	if row == nil {
		return nil, apperr.NotFound("内容授权不存在")
	}
	allowed := false
	if caller != nil {
		if caller.PlatformAdmin {
			allowed = true
		} else if caller.Merchant != nil && hasContentPermission(caller.Merchant) &&
			(row.ContentMerchantID == caller.Merchant.MerchantID || (row.LicensorType == LicensorTypeMerchant && row.LicensorID == caller.Merchant.MerchantID)) {
			allowed = true
		}
	}
	if !allowed {
		return nil, apperr.Forbidden("没有操作权限")
	}
	if row.Status == LicenseStatusRevoked {
		return row, nil
	}
	before := map[string]any{"status": row.Status, "expires_at": row.ExpiresAt}
	row.Status = LicenseStatusRevoked
	row.RevokedAt = timePtr(now)
	row.UpdatedAt = now
	var withdrawn, publishedMarked int
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		if err := s.repo.SaveContentLicense(ctx, row); err != nil {
			return err
		}
		tasks, err := s.repo.ListDistributionTasksByLicenseID(ctx, row.ID)
		if err != nil {
			return err
		}
		for i := range tasks {
			task := &tasks[i]
			switch task.Status {
			case TaskStatusPublished:
				task.ResultJSON = mergeJSONMap(task.ResultJSON, map[string]any{
					"license_revoked":    true,
					"license_revoked_at": now,
					"notice":             "内容授权已撤回，请通知渠道删除已发布内容",
				})
				task.UpdatedAt = now
				if err := s.repo.SaveDistributionTask(ctx, task); err != nil {
					return err
				}
				publishedMarked++
			case TaskStatusWithdrawn:
				// 已撤回任务无需重复处理。
			default:
				prev := task.Status
				task.ResultJSON = mergeJSONMap(task.ResultJSON, map[string]any{
					"license_revoked":  true,
					"withdrawn_reason": "license_revoked",
					"withdrawn_at":     now,
					"withdrawn_by":     actor.UserID,
					"previous_status":  prev,
				})
				task.Status = TaskStatusWithdrawn
				task.UpdatedAt = now
				if err := s.repo.SaveDistributionTask(ctx, task); err != nil {
					return err
				}
				withdrawn++
				_ = s.repo.InsertEventLogIgnore(ctx, newID(), "", "", derefStr(task.MerchantID), "", actor.UserID,
					"system", "distribution_task_withdrawn",
					marshalJSON(map[string]any{"task_id": task.ID, "license_id": row.ID, "reason": "license_revoked", "previous_status": prev}),
					now, "distribution_task_withdrawn:"+task.ID+":license_revoked", now)
			}
		}
		ev := actor.event(OwnerTypeMerchant, row.ContentMerchantID, "content_license.revoke", "content_license", row.ID, before, map[string]any{
			"status": row.Status, "revoked_at": now,
			"withdrawn_tasks": withdrawn, "published_tasks_notified": publishedMarked,
		})
		return audit.Record(ctx, tx, ev)
	})
	if txErr != nil {
		return nil, dbErr(txErr)
	}
	return row, nil
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// GetContentPool 查询已授权进入城市内容池的内容。
func (s *Service) GetContentPool(ctx context.Context, caller *Caller, cityFilter string, page Page) ([]ContentRow, int64, *apperr.E) {
	if caller == nil {
		return nil, 0, apperr.Forbidden("没有操作权限")
	}
	cityFilter = strings.TrimSpace(cityFilter)
	var cityIDs []string
	switch {
	case caller.PlatformAdmin:
		// 平台管理员可见全平台内容池，可按城市筛选。
	case caller.City != nil:
		if cityFilter != "" && !caller.HasCity(cityFilter) {
			return nil, 0, apperr.Forbidden("无权访问该城市内容池")
		}
		cityIDs = append([]string{}, caller.CityIDs...)
		if cityFilter != "" {
			cityIDs = []string{cityFilter}
		}
	default:
		return nil, 0, apperr.Forbidden("没有操作权限")
	}
	now := s.now()
	if err := s.repo.ExpireOverdueLicenses(ctx, now); err != nil {
		return nil, 0, dbErr(err)
	}
	rows, total, err := s.repo.ListContentPool(ctx, cityIDs, cityFilter, now, page.Offset(), page.Limit())
	if err != nil {
		return nil, 0, dbErr(err)
	}
	return rows, total, nil
}

// requireActiveLicense 校验内容授权仍有效（审批前复检使用）。
func (s *Service) requireActiveLicense(ctx context.Context, licenseID, contentID string, now time.Time) (*ContentLicenseRow, *apperr.E) {
	lic, err := s.repo.GetContentLicenseByID(ctx, licenseID)
	if err != nil {
		return nil, dbErr(err)
	}
	if lic == nil || lic.ContentID != contentID {
		return nil, apperr.RuleViolation("内容授权不存在或与内容不匹配")
	}
	if lic.Status != LicenseStatusActive || (lic.ExpiresAt != nil && !lic.ExpiresAt.After(now)) {
		return nil, apperr.RuleViolation("内容授权已失效或已撤回")
	}
	return lic, nil
}
