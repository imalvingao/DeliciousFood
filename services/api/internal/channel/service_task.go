package channel

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/channel/adapter"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/audit"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/featureflag"
)

// canTransitionTask 判断分发任务状态机是否允许 from → to（纯函数，便于单测）。
//
// 状态机（架构 §4.7）：
//   - draft → pending_review → approved | rejected；
//   - approved → ready → published | failed；
//   - 任意未发布态可 withdrawn；
//   - published → withdrawn；
//   - failed → pending_review（重新提交并经人工审批后重试）。
func canTransitionTask(from, to string) bool {
	switch from {
	case TaskStatusDraft:
		return to == TaskStatusPendingReview || to == TaskStatusWithdrawn
	case TaskStatusPendingReview:
		return to == TaskStatusApproved || to == TaskStatusRejected || to == TaskStatusWithdrawn
	case TaskStatusApproved:
		return to == TaskStatusReady || to == TaskStatusWithdrawn
	case TaskStatusRejected:
		return to == TaskStatusPendingReview || to == TaskStatusWithdrawn
	case TaskStatusReady:
		return to == TaskStatusPublished || to == TaskStatusFailed || to == TaskStatusWithdrawn
	case TaskStatusFailed:
		return to == TaskStatusPendingReview || to == TaskStatusWithdrawn
	case TaskStatusPublished:
		return to == TaskStatusWithdrawn
	default:
		return false
	}
}

func validTaskStatus(status string) bool {
	switch status {
	case TaskStatusDraft, TaskStatusPendingReview, TaskStatusApproved, TaskStatusRejected,
		TaskStatusReady, TaskStatusPublished, TaskStatusFailed, TaskStatusWithdrawn:
		return true
	default:
		return false
	}
}

// TaskCreateInput 是创建分发任务输入。
type TaskCreateInput struct {
	ContentID      string
	AccountID      string
	LicenseID      string
	Title          string
	Body           string
	MediaURLs      []string // nil 表示沿用内容媒体；非 nil（含空切片）按请求值存储
	ScheduledAt    *time.Time
	IdempotencyKey string
}

// TaskListFilter 是分发任务列表过滤条件。
type TaskListFilter struct {
	Page      Page
	Status    string
	AccountID string
	// AdminRoute 为 true：仅平台管理员可访问，查看全部任务。
	AdminRoute bool
	// AgentRoute 为 true：城市运营/代理视角（平台管理员可查看全部）。
	AgentRoute bool
}

// TaskPatch 是分发任务编辑输入。
type TaskPatch struct {
	Title          *string
	Body           *string
	MediaURLs      *[]string
	ScheduledAt    *time.Time
	ScheduledAtSet bool
}

// ManualPublishInput 是人工发布录入输入。
type ManualPublishInput struct {
	PublishRef  string
	PublishURL  string
	PublishedAt *time.Time
	Result      map[string]any
}

// AttributionData 是分发任务归因查询结果。
type AttributionData struct {
	Task       *DistributionTaskRow
	Stats      ShareEventStats
	Available  bool
	Note       string
	Token      string
	UpdatedAt  time.Time
	PublishURL *string
}

func hashRef(prefix, raw string) string {
	sum := sha256.Sum256([]byte(prefix + ":" + raw))
	return hex.EncodeToString(sum[:])
}

// buildAttribution 生成分发归因参数与签名分享令牌（纯确定性，含 task_id/share_token/landing_url/utm）。
func (s *Service) buildAttribution(taskID string, content *ContentRow, ch *ChannelRow, cityID, merchantID string, now time.Time) ([]byte, map[string]any, *apperr.E) {
	expires := now.Add(DistributionAttributionTTL)
	sharerRef := hashRef("distribution", taskID)
	payload := map[string]any{
		"merchant_id": content.MerchantID,
		"content_id":  content.ID,
		"task_id":     taskID,
		"channel_id":  ch.Provider,
		"source":      "distribution",
		"sharer_ref":  sharerRef,
		"exp":         expires.Unix(),
	}
	if strings.TrimSpace(cityID) != "" {
		payload["city_id"] = cityID
	}
	token, err := s.SignShareToken(payload)
	if err != nil {
		return nil, nil, apperr.Internal("")
	}
	landing := s.publicBase + "/share/" + token
	attr := map[string]any{
		"task_id":      taskID,
		"share_token":  token,
		"landing_url":  landing,
		"channel":      ch.Provider,
		"channel_code": ch.Provider,
		"utm_source":   "deliciousfood",
		"utm_medium":   "channel",
		"utm_campaign": "distribution",
		"utm_content":  taskID,
		"utm": map[string]any{
			"source": "deliciousfood", "medium": "channel", "campaign": "distribution", "content": taskID,
		},
		"expires_at": expires.UTC().Format(time.RFC3339),
		"sharer_ref": sharerRef,
		"source":     "distribution",
	}
	_ = merchantID
	return marshalJSON(attr), attr, nil
}

func (s *Service) canViewTask(caller *Caller, task *DistributionTaskRow) *apperr.E {
	if caller == nil || task == nil {
		return apperr.Forbidden("没有操作权限")
	}
	if caller.PlatformAdmin {
		return nil
	}
	switch task.OwnerType {
	case OwnerTypeMerchant:
		if caller.Merchant != nil && caller.Merchant.MerchantID == task.OwnerID {
			return nil
		}
	case OwnerTypeCity:
		if caller.City != nil && caller.HasCity(task.OwnerID) {
			return nil
		}
	}
	return apperr.Forbidden("没有操作权限")
}

func (s *Service) canManageTask(caller *Caller, task *DistributionTaskRow) *apperr.E {
	if caller == nil || task == nil {
		return apperr.Forbidden("没有操作权限")
	}
	if caller.PlatformAdmin {
		return nil
	}
	switch task.OwnerType {
	case OwnerTypeMerchant:
		if caller.Merchant != nil && caller.Merchant.MerchantID == task.OwnerID && hasContentPermission(caller.Merchant) {
			return nil
		}
	case OwnerTypeCity:
		if caller.City != nil && caller.HasCity(task.OwnerID) {
			return nil
		}
	}
	return apperr.Forbidden("没有操作权限")
}

// isMockOwnerAllowed 校验调用者是否可对指定渠道账号创建任务（返回任务 owner 推导结果）。
func (s *Service) authorizeAccountForTask(caller *Caller, account *ChannelAccountRow, agentRoute bool) *apperr.E {
	if caller == nil || account == nil {
		return apperr.Forbidden("没有操作权限")
	}
	if agentRoute {
		if account.OwnerType != OwnerTypeCity {
			return apperr.RuleViolation("城市分发任务必须使用城市官方/代理渠道账号")
		}
		if caller.PlatformAdmin {
			return nil
		}
		if caller.City == nil || !caller.HasCity(account.OwnerID) {
			return apperr.Forbidden("没有操作权限")
		}
		return nil
	}
	if caller.PlatformAdmin {
		return nil
	}
	switch account.OwnerType {
	case OwnerTypeMerchant:
		if caller.Merchant == nil || caller.Merchant.MerchantID != account.OwnerID {
			return apperr.Forbidden("没有操作权限")
		}
		if !hasContentPermission(caller.Merchant) {
			return apperr.Forbidden("没有操作权限")
		}
		return nil
	case OwnerTypeCity:
		if caller.City == nil || !caller.HasCity(account.OwnerID) {
			return apperr.Forbidden("没有操作权限")
		}
		return nil
	default:
		return apperr.Forbidden("没有操作权限")
	}
}

func taskFeatureScope(task *DistributionTaskRow) featureflag.Scope {
	sc := featureflag.Scope{}
	if task == nil {
		return sc
	}
	if task.CityID != nil {
		sc.CityID = *task.CityID
	}
	if task.MerchantID != nil {
		sc.MerchantID = *task.MerchantID
	}
	return sc
}

func accountMatchesLicense(lic *ContentLicenseRow, account *ChannelAccountRow) bool {
	if lic == nil || account == nil {
		return false
	}
	if !licenseScopeMatches(lic.AllowedScopeJSON, LicenseScopeChannelDistribution) {
		return false
	}
	switch account.OwnerType {
	case OwnerTypeMerchant:
		return lic.LicenseeType == LicenseeTypeMerchant && lic.LicenseeID == account.OwnerID
	case OwnerTypeCity:
		return (lic.LicenseeType == LicenseeTypeCityOperator || lic.LicenseeType == LicenseeTypeCityAgent) && lic.LicenseeID == account.OwnerID
	case OwnerTypePlatform:
		return true
	default:
		return false
	}
}

// CreateTask 创建分发任务（draft）。
func (s *Service) CreateTask(ctx context.Context, caller *Caller, actor Actor, in TaskCreateInput, agentRoute bool) (*DistributionTaskRow, *apperr.E) {
	if caller == nil {
		return nil, apperr.Forbidden("没有操作权限")
	}
	if agentRoute && !caller.PlatformAdmin && caller.City == nil {
		return nil, apperr.Forbidden("没有操作权限")
	}
	idemKey := strings.TrimSpace(in.IdempotencyKey)
	if idemKey != "" {
		existing, err := s.repo.GetDistributionTaskByIdempotencyKey(ctx, idemKey)
		if err != nil {
			return nil, dbErr(err)
		}
		if existing != nil {
			if appErr := s.canViewTask(caller, existing); appErr != nil {
				return nil, apperr.Conflict("幂等键已被其他任务占用")
			}
			return existing, nil
		}
	}
	contentID := strings.TrimSpace(in.ContentID)
	accountID := strings.TrimSpace(in.AccountID)
	if contentID == "" {
		return nil, apperr.Validation("content_id 不能为空")
	}
	if accountID == "" {
		return nil, apperr.Validation("channel_account_id 不能为空")
	}
	account, err := s.repo.GetChannelAccountByID(ctx, accountID)
	if err != nil {
		return nil, dbErr(err)
	}
	if account == nil {
		return nil, apperr.NotFound("渠道账号不存在")
	}
	if appErr := s.authorizeAccountForTask(caller, account, agentRoute); appErr != nil {
		return nil, appErr
	}
	ch, err := s.repo.GetChannelByID(ctx, account.ChannelID)
	if err != nil {
		return nil, dbErr(err)
	}
	if ch == nil {
		return nil, apperr.NotFound("渠道不存在")
	}
	content, err := s.repo.GetContentByID(ctx, contentID)
	if err != nil {
		return nil, dbErr(err)
	}
	if content == nil || content.DeletedAt != nil {
		return nil, apperr.NotFound("内容不存在")
	}
	if content.ReviewStatus != "approved" {
		return nil, apperr.RuleViolation("内容未通过审核，不能创建分发任务")
	}
	if account.Status != AccountStatusActive || account.AuthStatus != AuthStatusAuthorized {
		return nil, apperr.RuleViolation("渠道账号未授权或已失效")
	}
	now := s.now()
	featureScope := featureflag.Scope{}
	if content.CityID != nil {
		featureScope.CityID = *content.CityID
	}
	featureScope.MerchantID = content.MerchantID
	if appErr := s.requireExternalAllowed(ctx, ch, featureScope); appErr != nil {
		return nil, appErr
	}
	if err := s.repo.ExpireOverdueLicenses(ctx, now); err != nil {
		return nil, dbErr(err)
	}
	var lic *ContentLicenseRow
	var implicitLicense bool
	if lid := strings.TrimSpace(in.LicenseID); lid != "" {
		checked, appErr := requireActiveLicenseInRepo(ctx, s, lid, contentID, now)
		if appErr != nil {
			return nil, appErr
		}
		if !accountMatchesLicense(checked, account) {
			return nil, apperr.RuleViolation("指定内容授权与被授权方或渠道账号归属不匹配")
		}
		lic = checked
	} else {
		found, err := s.repo.FindActiveLicenseForTask(ctx, contentID, account.OwnerType, account.OwnerID, now)
		if err != nil {
			return nil, dbErr(err)
		}
		if found != nil && accountMatchesLicense(found, account) {
			lic = found
		} else if account.OwnerType == OwnerTypeMerchant && content.MerchantID == account.OwnerID {
			// 商户自有内容在本商户渠道账号分发：默认仅商户自身展示，隐式创建 channel_distribution 授权。
			scopeObj := map[string]any{"scopes": []string{LicenseScopeChannelDistribution}, "channels": []string{}, "expires_at": nil}
			lic = &ContentLicenseRow{
				ID: newID(), ContentID: contentID,
				LicensorType: LicensorTypeMerchant, LicensorID: content.MerchantID,
				LicenseeType: LicenseeTypeMerchant, LicenseeID: account.OwnerID,
				AllowedScopeJSON: marshalJSON(scopeObj), Status: LicenseStatusActive,
				CreatedBy: nilIfEmpty(actor.UserID), CreatedAt: now, UpdatedAt: now,
				ContentMerchantID: content.MerchantID,
			}
			implicitLicense = true
		} else {
			return nil, apperr.RuleViolation("缺少有效的内容授权（需具备 channel_distribution 授权）")
		}
	}

	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = strings.TrimSpace(content.Title)
	}
	if title == "" {
		return nil, apperr.Validation("title 不能为空")
	}
	if runeLen(title) > 200 {
		return nil, apperr.Validation("title 过长")
	}
	bodyStr := in.Body
	if strings.TrimSpace(bodyStr) == "" && content.Body != nil {
		bodyStr = *content.Body
	}
	if runeLen(bodyStr) > 10000 {
		return nil, apperr.Validation("body 过长")
	}
	var media []string
	if in.MediaURLs != nil {
		media = append([]string{}, in.MediaURLs...)
	} else {
		media = parseStringArray(content.MediaIDsJSON)
	}
	var cityID *string
	if content.CityID != nil && strings.TrimSpace(*content.CityID) != "" {
		c := *content.CityID
		cityID = &c
	} else if account.OwnerType == OwnerTypeCity {
		c := account.OwnerID
		cityID = &c
	} else if m, err := s.repo.GetMerchantByID(ctx, content.MerchantID); err == nil && m != nil && m.CityID != "" {
		c := m.CityID
		cityID = &c
	}
	merchantID := content.MerchantID
	taskID := newID()
	attrJSON, _, appErr := s.buildAttribution(taskID, content, ch, derefStr(cityID), merchantID, now)
	if appErr != nil {
		return nil, appErr
	}
	row := &DistributionTaskRow{
		ID: taskID, ContentID: contentID, LicenseID: lic.ID, AccountID: account.ID, ChannelID: ch.ID,
		OwnerType: account.OwnerType, OwnerID: account.OwnerID,
		CityID: cityID, MerchantID: nilIfEmpty(merchantID),
		Title: title, Body: nilIfEmpty(bodyStr), MediaIDsJSON: marshalJSON(media),
		Status: TaskStatusDraft, ApprovalStatus: ApprovalPending,
		AttributionJSON: attrJSON, ScheduledAt: timePtrIf(in.ScheduledAt),
		IdempotencyKey: nilIfEmpty(idemKey), CreatedBy: nilIfEmpty(actor.UserID),
		CreatedAt: now, UpdatedAt: now, ChannelCode: ch.Provider,
	}
	if in.ScheduledAt != nil && !in.ScheduledAt.UTC().IsZero() {
		sched := in.ScheduledAt.UTC()
		row.ScheduledAt = &sched
	}
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		if implicitLicense {
			if err := s.repo.InsertContentLicense(ctx, lic); err != nil {
				return err
			}
			ev := actor.event(OwnerTypeMerchant, content.MerchantID, "content_license.create_implicit", "content_license", lic.ID, nil, map[string]any{
				"content_id": contentID, "licensee_type": LicenseeTypeMerchant, "licensee_id": account.OwnerID,
				"scope": LicenseScopeChannelDistribution, "reason": "merchant_self_distribution",
			})
			if err := audit.Record(ctx, tx, ev); err != nil {
				return err
			}
		}
		if err := s.repo.InsertDistributionTask(ctx, row); err != nil {
			return err
		}
		ev := actor.event(row.OwnerType, row.OwnerID, "distribution_task.create", "distribution_task", row.ID, nil, map[string]any{
			"content_id": contentID, "license_id": lic.ID, "channel_account_id": account.ID,
			"channel_code": ch.Provider, "status": row.Status,
		})
		if err := audit.Record(ctx, tx, ev); err != nil {
			return err
		}
		return s.repo.InsertEventLogIgnore(ctx, newID(), "", derefStr(cityID), merchantID, ch.ID, actor.UserID,
			"system", "distribution_task_created",
			marshalJSON(map[string]any{"task_id": row.ID, "content_id": contentID, "account_id": account.ID, "channel": ch.Provider}),
			now, "distribution_task_created:"+row.ID, now)
	})
	if txErr != nil {
		return nil, dbErr(txErr)
	}
	return row, nil
}

func requireActiveLicenseInRepo(ctx context.Context, s *Service, licenseID, contentID string, now time.Time) (*ContentLicenseRow, *apperr.E) {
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

// ListTasks 按调用者授权范围列出分发任务。
func (s *Service) ListTasks(ctx context.Context, caller *Caller, f TaskListFilter) ([]DistributionTaskRow, int64, *apperr.E) {
	if caller == nil {
		return nil, 0, apperr.Forbidden("没有操作权限")
	}
	status := strings.TrimSpace(f.Status)
	if status != "" && !validTaskStatus(status) {
		return nil, 0, apperr.Validation("status 非法")
	}
	rf := DistributionTaskFilter{
		Status: status, AccountID: strings.TrimSpace(f.AccountID),
		Offset: f.Page.Offset(), Limit: f.Page.Limit(),
	}
	switch {
	case f.AdminRoute:
		if !caller.PlatformAdmin {
			return nil, 0, apperr.Forbidden("没有操作权限")
		}
		rf.AllowAll = true
	case f.AgentRoute:
		if caller.PlatformAdmin {
			rf.AllowAll = true
		} else if caller.City != nil {
			rf.OwnerType = OwnerTypeCity
			rf.OwnerIDs = append([]string{}, caller.CityIDs...)
		} else {
			return nil, 0, apperr.Forbidden("没有操作权限")
		}
	default:
		switch {
		case caller.PlatformAdmin:
			rf.AllowAll = true
		case caller.Merchant != nil:
			rf.OwnerType = OwnerTypeMerchant
			rf.OwnerIDs = []string{caller.Merchant.MerchantID}
		case caller.City != nil:
			rf.OwnerType = OwnerTypeCity
			rf.OwnerIDs = append([]string{}, caller.CityIDs...)
		default:
			return nil, 0, apperr.Forbidden("没有操作权限")
		}
	}
	rows, total, err := s.repo.ListDistributionTasks(ctx, rf)
	if err != nil {
		return nil, 0, dbErr(err)
	}
	return rows, total, nil
}

// GetTask 返回分发任务详情（按归属校验）。
func (s *Service) GetTask(ctx context.Context, caller *Caller, id string) (*DistributionTaskRow, *apperr.E) {
	row, err := s.repo.GetDistributionTaskByID(ctx, id)
	if err != nil {
		return nil, dbErr(err)
	}
	if row == nil {
		return nil, apperr.NotFound("分发任务不存在")
	}
	if appErr := s.canViewTask(caller, row); appErr != nil {
		return nil, appErr
	}
	return row, nil
}

// UpdateTask 更新草稿/被驳回/失败任务的内容。
func (s *Service) UpdateTask(ctx context.Context, caller *Caller, actor Actor, id string, p TaskPatch) (*DistributionTaskRow, *apperr.E) {
	row, err := s.repo.GetDistributionTaskByID(ctx, id)
	if err != nil {
		return nil, dbErr(err)
	}
	if row == nil {
		return nil, apperr.NotFound("分发任务不存在")
	}
	if appErr := s.canManageTask(caller, row); appErr != nil {
		return nil, appErr
	}
	switch row.Status {
	case TaskStatusDraft, TaskStatusRejected, TaskStatusFailed:
	default:
		return nil, apperr.InvalidStateTransition(row.Status, row.Status, "当前状态不可编辑分发任务")
	}
	before := map[string]any{"title": row.Title, "body": row.Body, "media_urls": parseStringArray(row.MediaIDsJSON), "scheduled_at": row.ScheduledAt}
	now := s.now()
	if p.Title != nil {
		v := strings.TrimSpace(*p.Title)
		if v == "" || runeLen(v) > 200 {
			return nil, apperr.Validation("title 非法")
		}
		row.Title = v
	}
	if p.Body != nil {
		if runeLen(*p.Body) > 10000 {
			return nil, apperr.Validation("body 过长")
		}
		row.Body = nilIfEmpty(*p.Body)
	}
	if p.MediaURLs != nil {
		row.MediaIDsJSON = marshalJSON(*p.MediaURLs)
	}
	if p.ScheduledAtSet {
		if p.ScheduledAt == nil {
			row.ScheduledAt = nil
		} else {
			sched := p.ScheduledAt.UTC()
			row.ScheduledAt = &sched
		}
	}
	row.UpdatedAt = now
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		if err := s.repo.SaveDistributionTask(ctx, row); err != nil {
			return err
		}
		ev := actor.event(row.OwnerType, row.OwnerID, "distribution_task.update", "distribution_task", row.ID, before, map[string]any{
			"title": row.Title, "body": row.Body, "media_urls": parseStringArray(row.MediaIDsJSON), "scheduled_at": row.ScheduledAt,
		})
		return audit.Record(ctx, tx, ev)
	})
	if txErr != nil {
		return nil, dbErr(txErr)
	}
	return row, nil
}

// SubmitTask 提交分发任务审核（draft/rejected/failed → pending_review）。
func (s *Service) SubmitTask(ctx context.Context, caller *Caller, actor Actor, id string) (*DistributionTaskRow, *apperr.E) {
	row, err := s.repo.GetDistributionTaskByID(ctx, id)
	if err != nil {
		return nil, dbErr(err)
	}
	if row == nil {
		return nil, apperr.NotFound("分发任务不存在")
	}
	if appErr := s.canManageTask(caller, row); appErr != nil {
		return nil, appErr
	}
	if !canTransitionTask(row.Status, TaskStatusPendingReview) {
		return nil, apperr.InvalidStateTransition(row.Status, TaskStatusPendingReview, "")
	}
	ch, err := s.repo.GetChannelByID(ctx, row.ChannelID)
	if err != nil {
		return nil, dbErr(err)
	}
	if ch == nil {
		return nil, apperr.NotFound("渠道不存在")
	}
	if appErr := s.requireExternalAllowed(ctx, ch, taskFeatureScope(row)); appErr != nil {
		return nil, appErr
	}
	now := s.now()
	account, err := s.repo.GetChannelAccountByID(ctx, row.AccountID)
	if err != nil {
		return nil, dbErr(err)
	}
	if account == nil || account.Status != AccountStatusActive || account.AuthStatus != AuthStatusAuthorized {
		return nil, apperr.RuleViolation("渠道账号未授权或已失效")
	}
	content, err := s.repo.GetContentByID(ctx, row.ContentID)
	if err != nil {
		return nil, dbErr(err)
	}
	if content == nil || content.DeletedAt != nil || content.ReviewStatus != "approved" {
		return nil, apperr.RuleViolation("内容未通过审核或已下架")
	}
	lic, appErr := requireActiveLicenseInRepo(ctx, s, row.LicenseID, row.ContentID, now)
	if appErr != nil {
		return nil, appErr
	}
	if !accountMatchesLicense(lic, account) {
		return nil, apperr.RuleViolation("内容授权与渠道账号归属不匹配")
	}
	before := row.Status
	row.Status = TaskStatusPendingReview
	row.ApprovalStatus = ApprovalPending
	row.ApprovedBy = nil
	row.ApprovedAt = nil
	row.RejectReason = nil
	row.ErrorMessage = nil
	row.SubmittedBy = nilIfEmpty(actor.UserID)
	row.UpdatedAt = now
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		if err := s.repo.SaveDistributionTask(ctx, row); err != nil {
			return err
		}
		ev := actor.event(row.OwnerType, row.OwnerID, "distribution_task.submit", "distribution_task", row.ID,
			map[string]any{"status": before}, map[string]any{"status": row.Status, "approval_status": row.ApprovalStatus})
		if err := audit.Record(ctx, tx, ev); err != nil {
			return err
		}
		return s.repo.InsertEventLogIgnore(ctx, newID(), "", derefStr(row.CityID), derefStr(row.MerchantID), row.ChannelID, actor.UserID,
			"system", "distribution_task_submitted",
			marshalJSON(map[string]any{"task_id": row.ID, "previous_status": before}),
			now, "", now)
	})
	if txErr != nil {
		return nil, dbErr(txErr)
	}
	return row, nil
}

// ApproveTask 审核通过分发任务：pending_review → approved → ready；
// 渠道 publish 能力可用（sandbox/production）时创建 outbox distribution_publish 异步发布，
// 否则生成素材走人工发布（manual-publish）。
func (s *Service) ApproveTask(ctx context.Context, caller *Caller, actor Actor, id, note string) (*DistributionTaskRow, *apperr.E) {
	if caller == nil || !caller.PlatformAdmin {
		return nil, apperr.Forbidden("没有操作权限")
	}
	row, err := s.repo.GetDistributionTaskByID(ctx, id)
	if err != nil {
		return nil, dbErr(err)
	}
	if row == nil {
		return nil, apperr.NotFound("分发任务不存在")
	}
	if !canTransitionTask(row.Status, TaskStatusApproved) {
		return nil, apperr.InvalidStateTransition(row.Status, TaskStatusApproved, "")
	}
	ch, err := s.repo.GetChannelByID(ctx, row.ChannelID)
	if err != nil {
		return nil, dbErr(err)
	}
	if ch == nil {
		return nil, apperr.NotFound("渠道不存在")
	}
	if appErr := s.requireExternalAllowed(ctx, ch, taskFeatureScope(row)); appErr != nil {
		return nil, appErr
	}
	now := s.now()
	account, err := s.repo.GetChannelAccountByID(ctx, row.AccountID)
	if err != nil {
		return nil, dbErr(err)
	}
	if account == nil || account.Status != AccountStatusActive || account.AuthStatus != AuthStatusAuthorized {
		return nil, apperr.RuleViolation("渠道账号未授权或已失效")
	}
	content, err := s.repo.GetContentByID(ctx, row.ContentID)
	if err != nil {
		return nil, dbErr(err)
	}
	if content == nil || content.DeletedAt != nil || content.ReviewStatus != "approved" {
		return nil, apperr.RuleViolation("内容未通过审核或已下架")
	}
	lic, appErr := requireActiveLicenseInRepo(ctx, s, row.LicenseID, row.ContentID, now)
	if appErr != nil {
		return nil, appErr
	}
	if !accountMatchesLicense(lic, account) {
		return nil, apperr.RuleViolation("内容授权与渠道账号归属不匹配")
	}
	ad, hasAdapter := s.adapters[ch.Provider]
	publishCapable := hasAdapter && ad != nil && ad.Capabilities().Usable(adapter.CapabilityPublish)
	publishMode := "manual"
	if publishCapable {
		publishMode = "auto"
	}
	attrMap := parseJSONMap(row.AttributionJSON)
	media := parseStringArray(row.MediaIDsJSON)
	material := map[string]any{
		"title": row.Title, "body": derefStr(row.Body), "media_urls": media,
		"share_token": attrMap["share_token"], "landing_url": attrMap["landing_url"],
		"channel": ch.Provider, "attribution": attrMap,
	}
	resultMap := parseJSONMap(row.ResultJSON)
	if resultMap == nil {
		resultMap = map[string]any{}
	}
	resultMap["material"] = material
	resultMap["publish_mode"] = publishMode
	resultMap["manual_required"] = !publishCapable
	if strings.TrimSpace(note) != "" {
		resultMap["review_note"] = strings.TrimSpace(note)
	}
	row.ResultJSON = marshalJSON(resultMap)

	before := row.Status
	if !canTransitionTask(row.Status, TaskStatusApproved) {
		return nil, apperr.InvalidStateTransition(row.Status, TaskStatusApproved, "")
	}
	row.Status = TaskStatusApproved
	row.ApprovalStatus = ApprovalApproved
	row.ApprovedBy = nilIfEmpty(actor.UserID)
	row.ApprovedAt = timePtr(now)
	row.RejectReason = nil
	row.ErrorMessage = nil
	if !canTransitionTask(row.Status, TaskStatusReady) {
		return nil, apperr.InvalidStateTransition(row.Status, TaskStatusReady, "")
	}
	row.Status = TaskStatusReady
	row.UpdatedAt = now

	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		if err := s.repo.SaveDistributionTask(ctx, row); err != nil {
			return err
		}
		if publishCapable {
			payload := map[string]any{
				"task_id": row.ID, "account_id": row.AccountID, "channel_code": ch.Provider,
				"content_id": row.ContentID, "title": row.Title, "body": derefStr(row.Body),
				"media_urls": media, "attribution": attrMap, "approved_by": actor.UserID,
			}
			nextRun := now
			if row.ScheduledAt != nil && row.ScheduledAt.After(now) {
				nextRun = row.ScheduledAt.UTC()
			}
			key := "distribution_publish:" + row.ID + ":r" + strconv.Itoa(row.RetryCount)
			if err := s.repo.EnqueueDistributionOutbox(ctx, row.ID, row.AccountID, marshalJSON(payload), nextRun, key, now); err != nil {
				return err
			}
		}
		ev := actor.event(row.OwnerType, row.OwnerID, "distribution_task.approve", "distribution_task", row.ID,
			map[string]any{"status": before, "approval_status": ApprovalPending},
			map[string]any{"status": row.Status, "approval_status": row.ApprovalStatus, "publish_mode": publishMode, "manual_required": !publishCapable})
		if err := audit.Record(ctx, tx, ev); err != nil {
			return err
		}
		return s.repo.InsertEventLogIgnore(ctx, newID(), "", derefStr(row.CityID), derefStr(row.MerchantID), row.ChannelID, actor.UserID,
			"system", "distribution_task_ready",
			marshalJSON(map[string]any{"task_id": row.ID, "publish_mode": publishMode}),
			now, "distribution_task_ready:"+row.ID+":"+strconv.FormatInt(now.UnixNano(), 10), now)
	})
	if txErr != nil {
		return nil, dbErr(txErr)
	}
	return row, nil
}

// RejectTask 驳回分发任务（pending_review → rejected）。
func (s *Service) RejectTask(ctx context.Context, caller *Caller, actor Actor, id, reason string) (*DistributionTaskRow, *apperr.E) {
	if caller == nil || !caller.PlatformAdmin {
		return nil, apperr.Forbidden("没有操作权限")
	}
	row, err := s.repo.GetDistributionTaskByID(ctx, id)
	if err != nil {
		return nil, dbErr(err)
	}
	if row == nil {
		return nil, apperr.NotFound("分发任务不存在")
	}
	if !canTransitionTask(row.Status, TaskStatusRejected) {
		return nil, apperr.InvalidStateTransition(row.Status, TaskStatusRejected, "")
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "审核驳回"
	}
	if runeLen(reason) > 512 {
		return nil, apperr.Validation("驳回原因过长")
	}
	now := s.now()
	before := row.Status
	row.Status = TaskStatusRejected
	row.ApprovalStatus = ApprovalRejected
	row.RejectReason = &reason
	row.ApprovedBy = nil
	row.ApprovedAt = nil
	row.UpdatedAt = now
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		if err := s.repo.SaveDistributionTask(ctx, row); err != nil {
			return err
		}
		ev := actor.event(row.OwnerType, row.OwnerID, "distribution_task.reject", "distribution_task", row.ID,
			map[string]any{"status": before, "approval_status": ApprovalPending},
			map[string]any{"status": row.Status, "approval_status": row.ApprovalStatus, "reject_reason": reason})
		if err := audit.Record(ctx, tx, ev); err != nil {
			return err
		}
		return s.repo.InsertEventLogIgnore(ctx, newID(), "", derefStr(row.CityID), derefStr(row.MerchantID), row.ChannelID, actor.UserID,
			"system", "distribution_task_rejected",
			marshalJSON(map[string]any{"task_id": row.ID, "reason": reason}),
			now, "", now)
	})
	if txErr != nil {
		return nil, dbErr(txErr)
	}
	return row, nil
}

// WithdrawTask 撤回分发任务（未发布态或已发布态 → withdrawn）。
func (s *Service) WithdrawTask(ctx context.Context, caller *Caller, actor Actor, id string) (*DistributionTaskRow, *apperr.E) {
	row, err := s.repo.GetDistributionTaskByID(ctx, id)
	if err != nil {
		return nil, dbErr(err)
	}
	if row == nil {
		return nil, apperr.NotFound("分发任务不存在")
	}
	if appErr := s.canManageTask(caller, row); appErr != nil {
		return nil, appErr
	}
	if !canTransitionTask(row.Status, TaskStatusWithdrawn) {
		return nil, apperr.InvalidStateTransition(row.Status, TaskStatusWithdrawn, "")
	}
	now := s.now()
	before := row.Status
	row.ResultJSON = mergeJSONMap(row.ResultJSON, map[string]any{
		"withdrawn_at": now, "withdrawn_by": actor.UserID, "previous_status": before,
	})
	row.Status = TaskStatusWithdrawn
	row.UpdatedAt = now
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		if err := s.repo.SaveDistributionTask(ctx, row); err != nil {
			return err
		}
		ev := actor.event(row.OwnerType, row.OwnerID, "distribution_task.withdraw", "distribution_task", row.ID,
			map[string]any{"status": before}, map[string]any{"status": row.Status, "withdrawn_at": now})
		if err := audit.Record(ctx, tx, ev); err != nil {
			return err
		}
		return s.repo.InsertEventLogIgnore(ctx, newID(), "", derefStr(row.CityID), derefStr(row.MerchantID), row.ChannelID, actor.UserID,
			"system", "distribution_task_withdrawn",
			marshalJSON(map[string]any{"task_id": row.ID, "previous_status": before}),
			now, "distribution_task_withdrawn:"+row.ID+":"+strconv.FormatInt(now.UnixNano(), 10), now)
	})
	if txErr != nil {
		return nil, dbErr(txErr)
	}
	return row, nil
}

// ManualPublishTask 人工发布结果回填（ready → published）。
func (s *Service) ManualPublishTask(ctx context.Context, caller *Caller, actor Actor, id string, in ManualPublishInput) (*DistributionTaskRow, *apperr.E) {
	row, err := s.repo.GetDistributionTaskByID(ctx, id)
	if err != nil {
		return nil, dbErr(err)
	}
	if row == nil {
		return nil, apperr.NotFound("分发任务不存在")
	}
	if appErr := s.canManageTask(caller, row); appErr != nil {
		return nil, appErr
	}
	ch, err := s.repo.GetChannelByID(ctx, row.ChannelID)
	if err != nil {
		return nil, dbErr(err)
	}
	if ch == nil {
		return nil, apperr.NotFound("渠道不存在")
	}
	if appErr := s.requireExternalAllowed(ctx, ch, taskFeatureScope(row)); appErr != nil {
		return nil, appErr
	}
	if !canTransitionTask(row.Status, TaskStatusPublished) {
		return nil, apperr.InvalidStateTransition(row.Status, TaskStatusPublished, "")
	}
	ref := strings.TrimSpace(in.PublishRef)
	urlStr := strings.TrimSpace(in.PublishURL)
	if ref == "" {
		return nil, apperr.Validation("publish_ref 不能为空")
	}
	if len(ref) > 255 {
		return nil, apperr.Validation("publish_ref 过长")
	}
	if urlStr == "" {
		return nil, apperr.Validation("publish_url 不能为空")
	}
	if len(urlStr) > 512 {
		return nil, apperr.Validation("publish_url 过长")
	}
	if !strings.Contains(urlStr, "://") {
		return nil, apperr.Validation("publish_url 格式非法")
	}
	now := s.now()
	publishedAt := now
	if in.PublishedAt != nil {
		publishedAt = in.PublishedAt.UTC()
	}
	before := row.Status
	resultUpdates := map[string]any{
		"publish_mode": "manual",
		"manual_publish": map[string]any{
			"publish_ref": ref, "publish_url": urlStr, "published_at": publishedAt, "result": in.Result,
		},
		"manual_required": false,
	}
	row.ResultJSON = mergeJSONMap(row.ResultJSON, resultUpdates)
	row.PublishRef = &ref
	row.PublishURL = &urlStr
	row.PublishedAt = timePtr(publishedAt)
	row.Status = TaskStatusPublished
	row.ErrorMessage = nil
	row.UpdatedAt = now
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		if err := s.repo.SaveDistributionTask(ctx, row); err != nil {
			return err
		}
		ev := actor.event(row.OwnerType, row.OwnerID, "distribution_task.manual_publish", "distribution_task", row.ID,
			map[string]any{"status": before},
			map[string]any{"status": row.Status, "publish_ref": ref, "publish_url": urlStr, "published_at": publishedAt})
		if err := audit.Record(ctx, tx, ev); err != nil {
			return err
		}
		return s.repo.InsertEventLogIgnore(ctx, newID(), "", derefStr(row.CityID), derefStr(row.MerchantID), row.ChannelID, actor.UserID,
			"system", "distribution_task_published",
			marshalJSON(map[string]any{"task_id": row.ID, "mode": "manual", "publish_ref": ref}),
			now, "distribution_task_published:"+row.ID, now)
	})
	if txErr != nil {
		return nil, dbErr(txErr)
	}
	return row, nil
}

// GetTaskAttribution 聚合分发任务归因事件计数（share_event 按 share_token 聚合，不编造数据）。
func (s *Service) GetTaskAttribution(ctx context.Context, caller *Caller, id string) (*AttributionData, *apperr.E) {
	row, err := s.repo.GetDistributionTaskByID(ctx, id)
	if err != nil {
		return nil, dbErr(err)
	}
	if row == nil {
		return nil, apperr.NotFound("分发任务不存在")
	}
	if appErr := s.canViewTask(caller, row); appErr != nil {
		return nil, appErr
	}
	attr := parseJSONMap(row.AttributionJSON)
	token := ""
	if attr != nil {
		if v, ok := attr["share_token"].(string); ok {
			token = strings.TrimSpace(v)
		}
	}
	data := &AttributionData{Task: row, Token: token, PublishURL: row.PublishURL, UpdatedAt: row.UpdatedAt}
	if token == "" {
		data.Available = false
		data.Note = "任务缺少归因令牌（share_token），无法关联分享事件"
		return data, nil
	}
	stats, err := s.repo.ShareEventStatsByToken(ctx, token)
	if err != nil {
		return nil, dbErr(err)
	}
	data.Stats = stats
	data.Available = stats.Total > 0
	if !data.Available {
		data.Note = "暂无归因事件数据（share_event 中未找到该分发令牌的事件）"
	} else {
		data.Note = "聚合 share_event 事件计数；未关联订单金额，gmv_fen 固定为 0"
		if stats.UpdatedAt != nil {
			data.UpdatedAt = stats.UpdatedAt.UTC()
		}
	}
	return data, nil
}

// ---- Worker：outbox distribution_publish 消费 ----

func payloadString(payload map[string]any, keys ...string) string {
	for _, key := range keys {
		if v, ok := payload[key]; ok {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return ""
}

func (s *Service) systemEvent(scopeType, scopeID, action, targetID string, before, after any) audit.Event {
	return audit.Event{
		ActorID: "system", ActorType: audit.ActorTypeSystem, ActorRole: "system",
		ScopeType: scopeType, ScopeID: scopeID, Action: action,
		TargetType: "distribution_task", TargetID: targetID, Before: before, After: after,
	}
}

func (s *Service) markTaskFailed(ctx context.Context, row *DistributionTaskRow, reason string, attempts int) error {
	now := s.now()
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "发布失败"
	}
	reason = truncateStr(reason, 512)
	before := row.Status
	row.Status = TaskStatusFailed
	row.ErrorMessage = &reason
	if attempts > row.RetryCount {
		row.RetryCount = attempts
	}
	row.ResultJSON = mergeJSONMap(row.ResultJSON, map[string]any{
		"failed_at": now, "failed_reason": reason, "failed_attempts": row.RetryCount,
	})
	row.UpdatedAt = now
	return s.withTx(ctx, func(tx *gorm.DB) error {
		if err := s.repo.SaveDistributionTask(ctx, row); err != nil {
			return err
		}
		ev := s.systemEvent(row.OwnerType, row.OwnerID, "distribution_task.failed", row.ID,
			map[string]any{"status": before}, map[string]any{"status": row.Status, "error_message": reason, "retry_count": row.RetryCount})
		if err := audit.Record(ctx, tx, ev); err != nil {
			return err
		}
		return s.repo.InsertEventLogIgnore(ctx, newID(), "", derefStr(row.CityID), derefStr(row.MerchantID), row.ChannelID, "system",
			"system", "distribution_task_failed",
			marshalJSON(map[string]any{"task_id": row.ID, "reason": reason, "retry_count": row.RetryCount}),
			now, "distribution_task_failed:"+row.ID+":"+strconv.FormatInt(now.UnixNano(), 10), now)
	})
}

// ProcessPublishTask 由 worker 消费 outbox distribution_publish：调用渠道适配器发布并推进状态机。
func (s *Service) ProcessPublishTask(ctx context.Context, payload map[string]any) error {
	taskID := payloadString(payload, "task_id", "distribution_task_id")
	if taskID == "" {
		return nil
	}
	row, err := s.repo.GetDistributionTaskByID(ctx, taskID)
	if err != nil {
		return err
	}
	if row == nil {
		return nil
	}
	if row.Status != TaskStatusReady {
		// 已撤回/已发布/人工回填/失败：幂等忽略。
		return nil
	}
	account, err := s.repo.GetChannelAccountByID(ctx, row.AccountID)
	if err != nil {
		return err
	}
	if account == nil || account.Status != AccountStatusActive || account.AuthStatus != AuthStatusAuthorized {
		return s.markTaskFailed(ctx, row, "渠道账号未授权或授权已撤回", row.RetryCount+1)
	}
	ad, ok := s.adapters[row.ChannelCode]
	if !ok || ad == nil {
		return s.markTaskFailed(ctx, row, "渠道适配器不存在: "+row.ChannelCode, row.RetryCount+1)
	}
	if !ad.Capabilities().Usable(adapter.CapabilityPublish) {
		return s.markTaskFailed(ctx, row, "渠道不具备自动发布能力，请使用人工发布", row.RetryCount+1)
	}
	req := adapter.PublishRequest{
		Provider: row.ChannelCode, TaskID: row.ID, ContentID: row.ContentID,
		AccountExternalID: account.ExternalID, Title: row.Title, Body: derefStr(row.Body),
		MediaURLs: parseStringArray(row.MediaIDsJSON), ScheduledAt: row.ScheduledAt,
		Attribution: parseJSONMap(row.AttributionJSON),
	}
	res, pubErr := ad.Publish(ctx, req)
	if pubErr != nil {
		if adapter.IsPermanent(pubErr) {
			return s.markTaskFailed(ctx, row, pubErr.Error(), row.RetryCount+1)
		}
		// 可重试失败：记录错误与重试次数，返回错误交由 worker 指数退避重试/进入死信。
		row.RetryCount++
		msg := truncateStr(pubErr.Error(), 512)
		row.ErrorMessage = &msg
		row.UpdatedAt = s.now()
		if err := s.repo.SaveDistributionTask(ctx, row); err != nil {
			return err
		}
		return pubErr
	}
	now := s.now()
	before := row.Status
	ref := strings.TrimSpace(res.PublishRef)
	urlStr := strings.TrimSpace(res.PublishURL)
	row.PublishRef = nilIfEmpty(ref)
	row.PublishURL = nilIfEmpty(urlStr)
	row.PublishedAt = timePtr(now)
	row.Status = TaskStatusPublished
	row.ErrorMessage = nil
	row.UpdatedAt = now
	row.ResultJSON = mergeJSONMap(row.ResultJSON, map[string]any{
		"publish_mode":   "auto",
		"adapter_result": res.Raw,
		"simulated":      res.Simulated,
		"publish_ref":    ref,
		"publish_url":    urlStr,
		"published_at":   now,
	})
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		if err := s.repo.SaveDistributionTask(ctx, row); err != nil {
			return err
		}
		ev := s.systemEvent(row.OwnerType, row.OwnerID, "distribution_task.published", row.ID,
			map[string]any{"status": before},
			map[string]any{"status": row.Status, "publish_ref": ref, "publish_url": urlStr, "simulated": res.Simulated})
		if err := audit.Record(ctx, tx, ev); err != nil {
			return err
		}
		return s.repo.InsertEventLogIgnore(ctx, newID(), "", derefStr(row.CityID), derefStr(row.MerchantID), row.ChannelID, "system",
			"system", "distribution_task_published",
			marshalJSON(map[string]any{"task_id": row.ID, "mode": "auto", "publish_ref": ref, "simulated": res.Simulated}),
			now, "distribution_task_published:"+row.ID, now)
	})
	if txErr != nil {
		return txErr
	}
	return nil
}

// HandlePublishDead 在 outbox 重试耗尽进入死信时把任务置为 failed（告警留痕，可重新提交审批后重试）。
func (s *Service) HandlePublishDead(ctx context.Context, payload map[string]any, errMsg string, attempts int) error {
	taskID := payloadString(payload, "task_id", "distribution_task_id")
	if taskID == "" {
		return nil
	}
	row, err := s.repo.GetDistributionTaskByID(ctx, taskID)
	if err != nil {
		return err
	}
	if row == nil || row.Status != TaskStatusReady {
		return nil
	}
	if strings.TrimSpace(errMsg) == "" {
		errMsg = "发布失败：超过最大重试次数"
	}
	return s.markTaskFailed(ctx, row, errMsg, attempts)
}
