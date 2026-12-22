package channel

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/idgen"
)

// Repo 是渠道域数据库访问层（所有读写经 db.Conn 复用上下文事务）。
type Repo struct {
	gdb *gorm.DB
}

// NewRepo 构造仓储。
func NewRepo(gdb *gorm.DB) *Repo { return &Repo{gdb: gdb} }

func (r *Repo) conn(ctx context.Context) *gorm.DB { return db.Conn(ctx, r.gdb) }

func jsonArg(b []byte) any {
	if len(b) == 0 {
		return nil
	}
	return string(b)
}

func strArg(p *string) any {
	if p == nil || strings.TrimSpace(*p) == "" {
		return nil
	}
	return *p
}

func nilIfEmpty(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}

const channelCols = "id, provider, name, capabilities_json, status, is_external, created_at, updated_at"
const channelAccountCols = "a.id, a.owner_type, a.owner_id, a.channel_id, a.display_name, a.external_id, a.auth_status, a.credential_ref, a.credential_meta_json, a.status, a.created_by, a.authorized_at, a.revoked_at, a.created_at, a.updated_at"
const contentLicenseCols = "l.id, l.content_id, l.licensor_type, l.licensor_id, l.licensee_type, l.licensee_id, l.allowed_scope_json, l.status, l.expires_at, l.revoked_at, l.created_by, l.created_at, l.updated_at, cp.merchant_id AS content_merchant_id"
const distributionTaskCols = "t.id, t.content_id, t.license_id, t.account_id, t.channel_id, t.owner_type, t.owner_id, t.city_id, t.merchant_id, t.title, t.body, t.media_ids_json, t.status, t.approval_status, t.approved_by, t.approved_at, t.reject_reason, t.publish_ref, t.publish_url, t.result_json, t.attribution_json, t.scheduled_at, t.published_at, t.error_message, t.retry_count, t.idempotency_key, t.submitted_by, t.created_by, t.created_at, t.updated_at"
const contentCols = "c.id, c.merchant_id, c.city_id, c.session_id, c.author_id, c.type, c.title, c.body, c.media_ids_json, c.tags_json, c.review_status, c.context, c.pinned, c.like_count, c.published_at, c.deleted_at, c.created_at, c.updated_at"

// ---- 地址/组织投影 ----

// ListChannels 返回全部渠道（按固定展示顺序）。
func (r *Repo) ListChannels(ctx context.Context) ([]ChannelRow, error) {
	var rows []ChannelRow
	err := r.conn(ctx).Raw(
		"SELECT " + channelCols + " FROM channel ORDER BY FIELD(provider, 'mock','wechat','douyin','kuaishou','meituan'), id ASC",
	).Scan(&rows).Error
	return rows, err
}

// GetChannelByProvider 按 provider 查询渠道（不存在返回 nil, nil）。
func (r *Repo) GetChannelByProvider(ctx context.Context, provider string) (*ChannelRow, error) {
	var rows []ChannelRow
	if err := r.conn(ctx).Raw("SELECT "+channelCols+" FROM channel WHERE provider = ?", provider).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// GetChannelByID 按主键查询渠道。
func (r *Repo) GetChannelByID(ctx context.Context, id string) (*ChannelRow, error) {
	var rows []ChannelRow
	if err := r.conn(ctx).Raw("SELECT "+channelCols+" FROM channel WHERE id = ?", id).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// FirstPlatformID 返回平台主键（单平台部署）。
func (r *Repo) FirstPlatformID(ctx context.Context) (string, error) {
	var id string
	err := r.conn(ctx).Raw("SELECT id FROM platform ORDER BY created_at ASC, id ASC LIMIT 1").Scan(&id).Error
	return id, err
}

// GetCityByID 查询城市投影（不存在返回 nil, nil）。
func (r *Repo) GetCityByID(ctx context.Context, id string) (*CityRow, error) {
	var rows []CityRow
	if err := r.conn(ctx).Raw("SELECT id, platform_id, name, status FROM city WHERE id = ?", id).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// GetMerchantByID 查询商户投影（不存在返回 nil, nil）。
func (r *Repo) GetMerchantByID(ctx context.Context, id string) (*MerchantRow, error) {
	var rows []MerchantRow
	if err := r.conn(ctx).Raw("SELECT id, platform_id, city_id, name, status FROM merchant WHERE id = ?", id).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// GetDishByID 查询菜品投影（不存在返回 nil, nil）。
func (r *Repo) GetDishByID(ctx context.Context, id string) (*DishRow, error) {
	var rows []DishRow
	if err := r.conn(ctx).Raw("SELECT id, merchant_id, name, image_url, status FROM dish WHERE id = ?", id).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// ---- 渠道账号 ----

// ChannelAccountFilter 是渠道账号列表过滤条件。
type ChannelAccountFilter struct {
	// AllowAll 为 true 时平台管理员可忽略 OwnerType/OwnerIDs 限定。
	AllowAll  bool
	OwnerType string   // DB 值：platform/city/merchant；空表示不限
	OwnerIDs  []string // 非 nil 时限定 owner_id 集合（空切片返回空结果）
	APIType   string   // city_operator/city_agent 过滤 city 账号
	Offset    int
	Limit     int
}

func (f ChannelAccountFilter) where() (string, []any) {
	var conds []string
	var args []any
	if !f.AllowAll {
		if f.OwnerType != "" {
			conds = append(conds, "a.owner_type = ?")
			args = append(args, f.OwnerType)
		}
		if f.OwnerIDs != nil {
			if len(f.OwnerIDs) == 0 {
				conds = append(conds, "1 = 0")
			} else {
				conds = append(conds, "a.owner_id IN ?")
				args = append(args, f.OwnerIDs)
			}
		}
	} else {
		if f.OwnerType != "" {
			conds = append(conds, "a.owner_type = ?")
			args = append(args, f.OwnerType)
		}
		if f.OwnerIDs != nil {
			if len(f.OwnerIDs) == 0 {
				conds = append(conds, "1 = 0")
			} else {
				conds = append(conds, "a.owner_id IN ?")
				args = append(args, f.OwnerIDs)
			}
		}
	}
	switch f.APIType {
	case APIOwnerCityOperator:
		conds = append(conds, "COALESCE(JSON_UNQUOTE(JSON_EXTRACT(a.credential_meta_json, '$.owner_api_type')), 'city_operator') = 'city_operator'")
	case APIOwnerCityAgent:
		conds = append(conds, "COALESCE(JSON_UNQUOTE(JSON_EXTRACT(a.credential_meta_json, '$.owner_api_type')), 'city_operator') = 'city_agent'")
	case APIOwnerMerchant:
		conds = append(conds, "a.owner_type = 'merchant'")
	case APIOwnerPlatform:
		conds = append(conds, "a.owner_type = 'platform'")
	}
	if len(conds) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

// ListChannelAccounts 分页查询渠道账号（联表渠道编码）。
func (r *Repo) ListChannelAccounts(ctx context.Context, f ChannelAccountFilter) ([]ChannelAccountRow, int64, error) {
	where, args := f.where()
	var total int64
	if err := r.conn(ctx).Raw("SELECT COUNT(*) FROM channel_account a"+where, args...).Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	if f.Limit <= 0 {
		f.Limit = 20
	}
	argsPage := append(append([]any{}, args...), f.Limit, f.Offset)
	var rows []ChannelAccountRow
	q := "SELECT " + channelAccountCols + ", ch.provider AS channel_code, ch.name AS channel_name " +
		"FROM channel_account a JOIN channel ch ON ch.id = a.channel_id" + where +
		" ORDER BY a.created_at DESC, a.id DESC LIMIT ? OFFSET ?"
	if err := r.conn(ctx).Raw(q, argsPage...).Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// GetChannelAccountByID 按 ID 查询渠道账号（不存在返回 nil, nil）。
func (r *Repo) GetChannelAccountByID(ctx context.Context, id string) (*ChannelAccountRow, error) {
	var rows []ChannelAccountRow
	q := "SELECT " + channelAccountCols + ", ch.provider AS channel_code, ch.name AS channel_name " +
		"FROM channel_account a JOIN channel ch ON ch.id = a.channel_id WHERE a.id = ?"
	if err := r.conn(ctx).Raw(q, id).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// GetChannelAccountByUnique 按唯一键查询（不存在返回 nil, nil）。
func (r *Repo) GetChannelAccountByUnique(ctx context.Context, channelID, ownerType, ownerID, externalID string) (*ChannelAccountRow, error) {
	var rows []ChannelAccountRow
	q := "SELECT " + channelAccountCols + ", ch.provider AS channel_code, ch.name AS channel_name " +
		"FROM channel_account a JOIN channel ch ON ch.id = a.channel_id " +
		"WHERE a.channel_id = ? AND a.owner_type = ? AND a.owner_id = ? AND a.external_id = ?"
	if err := r.conn(ctx).Raw(q, channelID, ownerType, ownerID, externalID).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// InsertChannelAccount 插入渠道账号。
func (r *Repo) InsertChannelAccount(ctx context.Context, a *ChannelAccountRow) error {
	return r.conn(ctx).Exec(
		"INSERT INTO channel_account (id, owner_type, owner_id, channel_id, display_name, external_id, auth_status, credential_ref, credential_meta_json, status, created_by, authorized_at, revoked_at, created_at, updated_at) "+
			"VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		a.ID, a.OwnerType, a.OwnerID, a.ChannelID, a.DisplayName, a.ExternalID, a.AuthStatus,
		strArg(a.CredentialRef), jsonArg(a.CredentialMetaJSON), a.Status, strArg(a.CreatedBy),
		a.AuthorizedAt, a.RevokedAt, a.CreatedAt, a.UpdatedAt,
	).Error
}

// SaveChannelAccount 更新渠道账号可变字段。
func (r *Repo) SaveChannelAccount(ctx context.Context, a *ChannelAccountRow) error {
	return r.conn(ctx).Exec(
		"UPDATE channel_account SET display_name = ?, external_id = ?, auth_status = ?, credential_ref = ?, credential_meta_json = ?, status = ?, authorized_at = ?, revoked_at = ?, updated_at = ? WHERE id = ?",
		a.DisplayName, a.ExternalID, a.AuthStatus, strArg(a.CredentialRef), jsonArg(a.CredentialMetaJSON),
		a.Status, a.AuthorizedAt, a.RevokedAt, a.UpdatedAt, a.ID,
	).Error
}

// ---- 内容授权 ----

// ContentLicenseFilter 是内容授权列表过滤条件。
type ContentLicenseFilter struct {
	AllowAll   bool
	MerchantID string
	CityIDs    []string
	Offset     int
	Limit      int
}

// ListContentLicenses 分页查询内容授权。
func (r *Repo) ListContentLicenses(ctx context.Context, f ContentLicenseFilter) ([]ContentLicenseRow, int64, error) {
	var conds []string
	var args []any
	if !f.AllowAll {
		switch {
		case f.MerchantID != "":
			conds = append(conds, "(l.licensor_type = 'merchant' AND l.licensor_id = ?) OR (l.licensee_type = 'merchant' AND l.licensee_id = ?) OR cp.merchant_id = ?")
			args = append(args, f.MerchantID, f.MerchantID, f.MerchantID)
		case f.CityIDs != nil:
			if len(f.CityIDs) == 0 {
				conds = append(conds, "1 = 0")
			} else {
				conds = append(conds, "l.licensee_type IN ('city_operator','city_agent') AND l.licensee_id IN ?")
				args = append(args, f.CityIDs)
			}
		default:
			conds = append(conds, "1 = 0")
		}
	}
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}
	base := " FROM content_license l JOIN content_post cp ON cp.id = l.content_id" + where
	var total int64
	if err := r.conn(ctx).Raw("SELECT COUNT(*)"+base, args...).Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	if f.Limit <= 0 {
		f.Limit = 20
	}
	pageArgs := append(append([]any{}, args...), f.Limit, f.Offset)
	var rows []ContentLicenseRow
	if err := r.conn(ctx).Raw("SELECT "+contentLicenseCols+base+" ORDER BY l.created_at DESC, l.id DESC LIMIT ? OFFSET ?", pageArgs...).Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// GetContentLicenseByID 按 ID 查询内容授权（不存在返回 nil, nil）。
func (r *Repo) GetContentLicenseByID(ctx context.Context, id string) (*ContentLicenseRow, error) {
	var rows []ContentLicenseRow
	q := "SELECT " + contentLicenseCols + " FROM content_license l JOIN content_post cp ON cp.id = l.content_id WHERE l.id = ?"
	if err := r.conn(ctx).Raw(q, id).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// FindDuplicateActiveLicense 查找同内容/被授权方/scope 的有效授权（用于防重复授予）。
func (r *Repo) FindDuplicateActiveLicense(ctx context.Context, contentID, licenseeType, licenseeID, scope string, now time.Time) (*ContentLicenseRow, error) {
	var rows []ContentLicenseRow
	q := "SELECT " + contentLicenseCols + " FROM content_license l JOIN content_post cp ON cp.id = l.content_id " +
		"WHERE l.content_id = ? AND l.licensee_type = ? AND l.licensee_id = ? AND l.status = 'active' " +
		"AND (l.expires_at IS NULL OR l.expires_at > ?) " +
		"AND JSON_CONTAINS(JSON_EXTRACT(l.allowed_scope_json, '$.scopes'), JSON_QUOTE(?)) LIMIT 1"
	if err := r.conn(ctx).Raw(q, contentID, licenseeType, licenseeID, now, scope).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// FindActiveLicenseForTask 自动匹配可用于渠道分发的内容授权（不存在返回 nil, nil）。
func (r *Repo) FindActiveLicenseForTask(ctx context.Context, contentID, accountOwnerType, accountOwnerID string, now time.Time) (*ContentLicenseRow, error) {
	var conds []string
	var args []any
	conds = append(conds, "l.content_id = ?", "l.status = 'active'", "(l.expires_at IS NULL OR l.expires_at > ?)")
	args = append(args, contentID, now)
	conds = append(conds, "JSON_CONTAINS(JSON_EXTRACT(l.allowed_scope_json, '$.scopes'), JSON_QUOTE('channel_distribution'))")
	switch accountOwnerType {
	case OwnerTypeMerchant:
		conds = append(conds, "l.licensee_type = 'merchant' AND l.licensee_id = ?")
		args = append(args, accountOwnerID)
	case OwnerTypeCity:
		conds = append(conds, "l.licensee_type IN ('city_operator','city_agent') AND l.licensee_id = ?")
		args = append(args, accountOwnerID)
	case OwnerTypePlatform:
		// 平台账号可由平台管理员使用任意有效 channel_distribution 授权。
	default:
		conds = append(conds, "1 = 0")
	}
	q := "SELECT " + contentLicenseCols + " FROM content_license l JOIN content_post cp ON cp.id = l.content_id WHERE " +
		strings.Join(conds, " AND ") + " ORDER BY l.created_at DESC, l.id DESC LIMIT 1"
	var rows []ContentLicenseRow
	if err := r.conn(ctx).Raw(q, args...).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// InsertContentLicense 插入内容授权。
func (r *Repo) InsertContentLicense(ctx context.Context, l *ContentLicenseRow) error {
	return r.conn(ctx).Exec(
		"INSERT INTO content_license (id, content_id, licensor_type, licensor_id, licensee_type, licensee_id, allowed_scope_json, status, expires_at, revoked_at, created_by, created_at, updated_at) "+
			"VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		l.ID, l.ContentID, l.LicensorType, l.LicensorID, l.LicenseeType, l.LicenseeID,
		jsonArg(l.AllowedScopeJSON), l.Status, l.ExpiresAt, l.RevokedAt, strArg(l.CreatedBy),
		l.CreatedAt, l.UpdatedAt,
	).Error
}

// SaveContentLicense 更新内容授权状态/撤回时间。
func (r *Repo) SaveContentLicense(ctx context.Context, l *ContentLicenseRow) error {
	return r.conn(ctx).Exec(
		"UPDATE content_license SET status = ?, expires_at = ?, revoked_at = ?, allowed_scope_json = ?, updated_at = ? WHERE id = ?",
		l.Status, l.ExpiresAt, l.RevokedAt, jsonArg(l.AllowedScopeJSON), l.UpdatedAt, l.ID,
	).Error
}

// ExpireOverdueLicenses 将已过期的 active 授权置为 expired。
func (r *Repo) ExpireOverdueLicenses(ctx context.Context, now time.Time) error {
	return r.conn(ctx).Exec(
		"UPDATE content_license SET status = 'expired', updated_at = ? WHERE status = 'active' AND expires_at IS NOT NULL AND expires_at <= ?",
		now, now,
	).Error
}

// ---- 内容投影与内容池 ----

// GetContentByID 按 ID 查询内容（不存在返回 nil, nil）。
func (r *Repo) GetContentByID(ctx context.Context, id string) (*ContentRow, error) {
	var rows []ContentRow
	if err := r.conn(ctx).Raw("SELECT "+contentCols+" FROM content_post c WHERE c.id = ?", id).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// ListContentPool 查询已授权进入城市内容池的内容（review_status=approved 且有效 city_pool 授权）。
func (r *Repo) ListContentPool(ctx context.Context, cityIDs []string, filterCityID string, now time.Time, offset, limit int) ([]ContentRow, int64, error) {
	conds := []string{
		"c.review_status = 'approved'",
		"c.deleted_at IS NULL",
		"l.status = 'active'",
		"(l.expires_at IS NULL OR l.expires_at > ?)",
		"JSON_CONTAINS(JSON_EXTRACT(l.allowed_scope_json, '$.scopes'), JSON_QUOTE('city_pool'))",
	}
	args := []any{now}
	if cityIDs != nil {
		if len(cityIDs) == 0 {
			return []ContentRow{}, 0, nil
		}
		conds = append(conds, "c.city_id IN ?", "l.licensee_type IN ('city_operator','city_agent')", "l.licensee_id IN ?")
		args = append(args, cityIDs, cityIDs)
	}
	if strings.TrimSpace(filterCityID) != "" {
		conds = append(conds, "c.city_id = ?")
		args = append(args, strings.TrimSpace(filterCityID))
	}
	where := " WHERE " + strings.Join(conds, " AND ")
	base := " FROM content_post c JOIN content_license l ON l.content_id = c.id" + where
	var total int64
	if err := r.conn(ctx).Raw("SELECT COUNT(DISTINCT c.id)"+base, args...).Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	if limit <= 0 {
		limit = 20
	}
	pageArgs := append(append([]any{}, args...), limit, offset)
	var rows []ContentRow
	q := "SELECT DISTINCT " + contentCols + base + " ORDER BY c.published_at DESC, c.created_at DESC, c.id DESC LIMIT ? OFFSET ?"
	if err := r.conn(ctx).Raw(q, pageArgs...).Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// ---- 分发任务 ----

// DistributionTaskFilter 是分发任务列表过滤条件。
type DistributionTaskFilter struct {
	AllowAll  bool
	OwnerType string
	OwnerIDs  []string
	Status    string
	AccountID string
	Offset    int
	Limit     int
}

// ListDistributionTasks 分页查询分发任务。
func (r *Repo) ListDistributionTasks(ctx context.Context, f DistributionTaskFilter) ([]DistributionTaskRow, int64, error) {
	var conds []string
	var args []any
	if !f.AllowAll {
		if f.OwnerType != "" {
			conds = append(conds, "t.owner_type = ?")
			args = append(args, f.OwnerType)
		}
		if f.OwnerIDs != nil {
			if len(f.OwnerIDs) == 0 {
				conds = append(conds, "1 = 0")
			} else {
				conds = append(conds, "t.owner_id IN ?")
				args = append(args, f.OwnerIDs)
			}
		}
	}
	if f.Status != "" {
		conds = append(conds, "t.status = ?")
		args = append(args, f.Status)
	}
	if f.AccountID != "" {
		conds = append(conds, "t.account_id = ?")
		args = append(args, f.AccountID)
	}
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}
	base := " FROM distribution_task t JOIN channel ch ON ch.id = t.channel_id" + where
	var total int64
	if err := r.conn(ctx).Raw("SELECT COUNT(*)"+base, args...).Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	if f.Limit <= 0 {
		f.Limit = 20
	}
	pageArgs := append(append([]any{}, args...), f.Limit, f.Offset)
	var rows []DistributionTaskRow
	if err := r.conn(ctx).Raw("SELECT "+distributionTaskCols+", ch.provider AS channel_code"+base+" ORDER BY t.created_at DESC, t.id DESC LIMIT ? OFFSET ?", pageArgs...).Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// GetDistributionTaskByID 按 ID 查询分发任务（不存在返回 nil, nil）。
func (r *Repo) GetDistributionTaskByID(ctx context.Context, id string) (*DistributionTaskRow, error) {
	var rows []DistributionTaskRow
	q := "SELECT " + distributionTaskCols + ", ch.provider AS channel_code FROM distribution_task t JOIN channel ch ON ch.id = t.channel_id WHERE t.id = ?"
	if err := r.conn(ctx).Raw(q, id).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// GetDistributionTaskByIdempotencyKey 按创建幂等键查询任务（不存在返回 nil, nil）。
func (r *Repo) GetDistributionTaskByIdempotencyKey(ctx context.Context, key string) (*DistributionTaskRow, error) {
	var rows []DistributionTaskRow
	q := "SELECT " + distributionTaskCols + ", ch.provider AS channel_code FROM distribution_task t JOIN channel ch ON ch.id = t.channel_id WHERE t.idempotency_key = ?"
	if err := r.conn(ctx).Raw(q, key).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// ListDistributionTasksByLicenseID 查询某内容授权关联的全部分发任务（撤回级联使用）。
func (r *Repo) ListDistributionTasksByLicenseID(ctx context.Context, licenseID string) ([]DistributionTaskRow, error) {
	var rows []DistributionTaskRow
	q := "SELECT " + distributionTaskCols + ", ch.provider AS channel_code FROM distribution_task t JOIN channel ch ON ch.id = t.channel_id WHERE t.license_id = ? ORDER BY t.id ASC"
	if err := r.conn(ctx).Raw(q, licenseID).Scan(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// InsertDistributionTask 插入分发任务。
func (r *Repo) InsertDistributionTask(ctx context.Context, t *DistributionTaskRow) error {
	return r.conn(ctx).Exec(
		"INSERT INTO distribution_task (id, content_id, license_id, account_id, channel_id, owner_type, owner_id, city_id, merchant_id, title, body, media_ids_json, status, approval_status, approved_by, approved_at, reject_reason, publish_ref, publish_url, result_json, attribution_json, scheduled_at, published_at, error_message, retry_count, idempotency_key, submitted_by, created_by, created_at, updated_at) "+
			"VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		t.ID, t.ContentID, t.LicenseID, t.AccountID, t.ChannelID, t.OwnerType, t.OwnerID,
		strArg(t.CityID), strArg(t.MerchantID), t.Title, strArg(t.Body), jsonArg(t.MediaIDsJSON),
		t.Status, t.ApprovalStatus, strArg(t.ApprovedBy), t.ApprovedAt, strArg(t.RejectReason),
		strArg(t.PublishRef), strArg(t.PublishURL), jsonArg(t.ResultJSON), jsonArg(t.AttributionJSON),
		t.ScheduledAt, t.PublishedAt, strArg(t.ErrorMessage), t.RetryCount, strArg(t.IdempotencyKey),
		strArg(t.SubmittedBy), strArg(t.CreatedBy), t.CreatedAt, t.UpdatedAt,
	).Error
}

// SaveDistributionTask 更新分发任务可变字段。
func (r *Repo) SaveDistributionTask(ctx context.Context, t *DistributionTaskRow) error {
	return r.conn(ctx).Exec(
		"UPDATE distribution_task SET title = ?, body = ?, media_ids_json = ?, status = ?, approval_status = ?, approved_by = ?, approved_at = ?, reject_reason = ?, publish_ref = ?, publish_url = ?, result_json = ?, attribution_json = ?, scheduled_at = ?, published_at = ?, error_message = ?, retry_count = ?, submitted_by = ?, updated_at = ? WHERE id = ?",
		t.Title, strArg(t.Body), jsonArg(t.MediaIDsJSON), t.Status, t.ApprovalStatus, strArg(t.ApprovedBy),
		t.ApprovedAt, strArg(t.RejectReason), strArg(t.PublishRef), strArg(t.PublishURL),
		jsonArg(t.ResultJSON), jsonArg(t.AttributionJSON), t.ScheduledAt, t.PublishedAt,
		strArg(t.ErrorMessage), t.RetryCount, strArg(t.SubmittedBy), t.UpdatedAt, t.ID,
	).Error
}

// ---- Outbox 与事件 ----

// EnqueueDistributionOutbox 写入 distribution_publish 异步任务（唯一键冲突忽略）。
func (r *Repo) EnqueueDistributionOutbox(ctx context.Context, taskID, accountID string, payload []byte, nextRun time.Time, idempotencyKey string, now time.Time) error {
	var next any
	if !nextRun.IsZero() {
		next = nextRun.UTC()
	}
	return r.conn(ctx).Exec(
		"INSERT IGNORE INTO outbox_task (id, task_type, aggregate_type, aggregate_id, payload_json, idempotency_key, status, attempts, max_attempts, next_run_at, created_at, updated_at) "+
			"VALUES (?, ?, 'distribution_task', ?, ?, ?, 'pending', 0, 5, ?, ?, ?)",
		idgen.New(), TaskTypeDistributionPublish, taskID, jsonArg(payload), idempotencyKey, next, now, now,
	).Error
}

// InsertEventLogIgnore 写入业务事件日志（dedup_key 冲突忽略）。
func (r *Repo) InsertEventLogIgnore(ctx context.Context, id, platformID, cityID, merchantID, channelID, userRef, source, eventType string, props []byte, occurredAt time.Time, dedupKey string, now time.Time) error {
	return r.conn(ctx).Exec(
		"INSERT IGNORE INTO event_log (id, platform_id, city_id, merchant_id, channel_id, user_ref, source, event_type, properties_json, occurred_at, dedup_key, created_at) "+
			"VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		id, strArg(nilIfEmpty(platformID)), strArg(nilIfEmpty(cityID)), strArg(nilIfEmpty(merchantID)),
		strArg(nilIfEmpty(channelID)), strArg(nilIfEmpty(userRef)), source, eventType, jsonArg(props),
		occurredAt.UTC(), strArg(nilIfEmpty(dedupKey)), now.UTC(),
	).Error
}

// ShareEventStatsByToken 按分享令牌聚合分享归因事件计数（views/clicks/bookings）。
func (r *Repo) ShareEventStatsByToken(ctx context.Context, token string) (ShareEventStats, error) {
	var out ShareEventStats
	if strings.TrimSpace(token) == "" {
		return out, nil
	}
	q := "SELECT " +
		"COALESCE(SUM(CASE WHEN event_type IN ('share_card_view','landing') THEN 1 ELSE 0 END), 0) AS views, " +
		"COALESCE(SUM(CASE WHEN event_type = 'click' THEN 1 ELSE 0 END), 0) AS clicks, " +
		"COALESCE(SUM(CASE WHEN event_type = 'convert' THEN 1 ELSE 0 END), 0) AS bookings, " +
		"COUNT(*) AS total, MAX(occurred_at) AS last_occurred_at " +
		"FROM share_event WHERE share_token = ?"
	if err := r.conn(ctx).Raw(q, token).Scan(&out).Error; err != nil {
		return out, err
	}
	return out, nil
}

// GetShareEventRawCount 返回事件总行数（用于区分“0 计数”与“无数据”的测试辅助）。
func (r *Repo) GetShareEventRawCount(ctx context.Context, token string) (int64, error) {
	var n int64
	err := r.conn(ctx).Raw("SELECT COUNT(*) FROM share_event WHERE share_token = ?", token).Scan(&n).Error
	return n, err
}
