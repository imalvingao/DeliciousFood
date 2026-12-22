// Package seed 实现幂等种子数据（架构 §2.3，T04）。
//
// 约定：
//   - 按自然键幂等 upsert：已存在的记录保持不变（不回写密码/状态/开关值，避免覆盖运营配置）；
//   - 生产种子（ModeProd）恰为：1 平台、1 城市（code 默认 CITY001，可用 SEED_CITY_CODE 覆盖）、
//     1 商户（owner 为商户管理员）、平台运营（platform_admin）、商户管理员（merchant_owner）、
//     各 1 条 provider=password 的 user_identity、6 个首期平台级 feature_flag；
//     1 条首期费率 tariff_version（saas_day_fee / 660 分 / v1 / active）；
//     首期试点白名单 pilot_whitelist（city 与 merchant 各 1 条 active）；不创建任何 agent；
//     禁止任何 TEST_ 前缀数据；
//   - 测试种子（ModeTest）仅创建 TEST_ 前缀的隔离数据（TEST_ 平台 / TEST_CITY / TEST_MERCHANT /
//     TEST_ 前缀用户与授权），不写生产数据；平台级 feature_flag 的 scope_id 固定为空串、无法按平台隔离，
//     因此测试种子不写 feature_flag，由测试 fixture 按需创建；
//   - 产品名称取配置占位（默认“夜宵共创”），不硬编码其它名称；
//   - 初始密码仅来自环境变量（SEED_PLATFORM_ADMIN_PASSWORD / SEED_MERCHANT_ADMIN_PASSWORD），
//     以 bcrypt(cost=12) 哈希写入 user_identity.credential_json，明文不落库、不打印、不记日志；
//   - 有新增记录时在业务事务内通过 platform/audit.Record 追加一条 seed.apply 审计（actor_type=system）。
package seed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/audit"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/featureflag"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/idgen"
)

// Mode 是种子运行模式。
type Mode string

// 种子运行模式取值。
const (
	ModeProd Mode = "prod"
	ModeTest Mode = "test"
)

// 种子约定的固定取值（与迁移 0002 默认值及已确认口径一致）。
const (
	// PlatformAdminUsername 是生产种子平台运营账号（user_identity.external_subject）。
	PlatformAdminUsername = "platform_admin"
	// MerchantAdminUsername 是生产种子商户管理员账号。
	MerchantAdminUsername = "merchant_owner"
	// TestPlatformAdminUsername 是测试种子平台运营账号（TEST_ 前缀）。
	TestPlatformAdminUsername = "TEST_platform_admin"
	// TestMerchantAdminUsername 是测试种子商户管理员账号（TEST_ 前缀）。
	TestMerchantAdminUsername = "TEST_merchant_owner"

	// DefaultCityName 是生产种子城市的占位名称（真实城市待定）。
	DefaultCityName = "示例城市"
	// DefaultMerchantName 是生产种子商户的占位名称（真实商户待定）。
	DefaultMerchantName = "示例商户"
	// DefaultCityTimezone 是城市默认时区。
	DefaultCityTimezone = "Asia/Shanghai"
	// DefaultBusinessDayCutoffHours 是营业日切换小时默认值（06:00 切日）。
	DefaultBusinessDayCutoffHours = 6

	// FeeTypeSaaSDayFee 是首期 SaaS 日费计费类型（与 billing 模块 CHECK 约束一致）。
	FeeTypeSaaSDayFee = "saas_day_fee"
	// DefaultSaaSDayFeeFen 是首期 SaaS 日费（6.6 元/有效营业日 = 660 分，已确认口径）。
	DefaultSaaSDayFeeFen = 660
	// DefaultTariffVersion 是生产种子写入的费率版本号。
	DefaultTariffVersion = 1
	// DefaultPilotWhitelistNote 是首期试点白名单备注。
	DefaultPilotWhitelistNote = "首期试点（生产种子）"

	// TestPrefix 是测试数据统一前缀（TEST_ 隔离）。
	TestPrefix = "TEST_"
	// TestCityCode 是测试种子城市编码。
	TestCityCode = "TEST_CITY"
	// TestCityName 是测试种子城市名称。
	TestCityName = "测试城市"
	// TestMerchantName 是测试种子商户名称。
	TestMerchantName = "TEST_MERCHANT"

	// EnvPlatformAdminPassword 是平台运营初始密码环境变量名（不记日志）。
	EnvPlatformAdminPassword = "SEED_PLATFORM_ADMIN_PASSWORD"
	// EnvMerchantAdminPassword 是商户管理员初始密码环境变量名（不记日志）。
	EnvMerchantAdminPassword = "SEED_MERCHANT_ADMIN_PASSWORD"

	// 角色与范围（与 role_grant CHECK 约束一致）。
	rolePlatformAdmin = "platform_admin"
	roleMerchantOwner = "merchant_owner"
	scopePlatform     = "platform"
	scopeMerchant     = "merchant"

	// identityProviderPassword 是密码身份 provider。
	identityProviderPassword = "password"
	// bcryptCost 与架构 §8.1 一致（bcrypt cost 12）。
	bcryptCost = 12
	// maxPasswordBytes 是 bcrypt 输入上限（72 字节）。
	maxPasswordBytes = 72
	// maxNameRunes 与表 VARCHAR(128) 对齐。
	maxNameRunes = 128
)

// 实体名（Result.Entities 的键及审计 target_type）。
const (
	EntityPlatform     = "platform"
	EntityCity         = "city"
	EntityMerchant     = "merchant"
	EntityUser         = "user"
	EntityUserIdentity = "user_identity"
	EntityRoleGrant    = "role_grant"
	EntityFeatureFlag  = "feature_flag"
	// EntityTariffVersion 是首期费率版本（T15 / T22）。
	EntityTariffVersion = "tariff_version"
	// EntityPilotWhitelist 是首期试点白名单（T05 / T22）。
	EntityPilotWhitelist = "pilot_whitelist"
	EntityAgent          = "agent"
)

// EntityOrder 是 Result 输出的实体顺序。
var EntityOrder = []string{
	EntityPlatform, EntityCity, EntityMerchant, EntityUser,
	EntityUserIdentity, EntityRoleGrant, EntityFeatureFlag,
	EntityTariffVersion, EntityPilotWhitelist, EntityAgent,
}

// defaultMerchantOwnerPermissions 与 user 模块商户所有者默认权限一致（session.edit/trade.redeem/content.publish）。
var defaultMerchantOwnerPermissions = []string{"session.edit", "trade.redeem", "content.publish"}

type flagSeed struct {
	key     string
	enabled bool
}

// firstPhaseFlags 是首期生产种子平台级开关（已确认口径：17 个 canonical key 中的 6 个显式落库）。
var firstPhaseFlags = []flagSeed{
	{key: featureflag.CityAgentEnabled, enabled: false},
	{key: featureflag.ChannelExternal, enabled: false},
	{key: featureflag.CityOfficialAccountEnable, enabled: false},
	{key: featureflag.AgentRevenueEnabled, enabled: false},
	{key: featureflag.PilotWhitelistOnly, enabled: true},
	{key: featureflag.BillingSaaSFee, enabled: true},
}

// FirstPhaseFlags 返回首期生产种子写入的平台级开关默认值（副本，供测试与文档校验）。
func FirstPhaseFlags() map[string]bool {
	out := make(map[string]bool, len(firstPhaseFlags))
	for _, f := range firstPhaseFlags {
		out[f.key] = f.enabled
	}
	return out
}

// EntityCount 是单个实体的新增/已存在计数。
type EntityCount struct {
	Created  int
	Existing int
}

// Result 是一次种子运行的结果摘要（不含任何口令或凭据）。
type Result struct {
	Mode         Mode
	PlatformID   string
	CityID       string
	MerchantID   string
	Entities     map[string]EntityCount
	AuditWritten bool
}

// CreatedTotal 返回本次新创建记录总数。
func (r *Result) CreatedTotal() int {
	n := 0
	for _, c := range r.Entities {
		n += c.Created
	}
	return n
}

// ExistingTotal 返回本次已存在（未变更）记录总数。
func (r *Result) ExistingTotal() int {
	n := 0
	for _, c := range r.Entities {
		n += c.Existing
	}
	return n
}

// Options 是种子运行参数。密码仅在需要创建对应 password 身份时必填。
type Options struct {
	Mode                  Mode
	PlatformName          string
	CityCode              string
	PlatformAdminPassword string
	MerchantAdminPassword string
	// Now 为零值时使用系统当前 UTC 时间。
	Now time.Time
}

// Normalize 校验并归一化运行参数。
func (o Options) Normalize() (Options, error) {
	o.PlatformName = strings.TrimSpace(o.PlatformName)
	o.CityCode = strings.TrimSpace(o.CityCode)
	switch o.Mode {
	case ModeProd, ModeTest:
	default:
		return Options{}, fmt.Errorf("seed: 运行模式非法: %q（仅支持 prod|test）", o.Mode)
	}
	if o.PlatformName == "" {
		return Options{}, errors.New("seed: 平台名称（PRODUCT_NAME）不能为空")
	}
	if utf8.RuneCountInString(o.PlatformName) > maxNameRunes {
		return Options{}, fmt.Errorf("seed: 平台名称长度超过 %d 字符", maxNameRunes)
	}
	if o.Mode == ModeTest {
		o.CityCode = TestCityCode
		return o, nil
	}
	if o.CityCode == "" {
		return Options{}, errors.New("seed: 生产种子城市编码（SEED_CITY_CODE）不能为空")
	}
	if err := validateCityCode(o.CityCode); err != nil {
		return Options{}, err
	}
	if strings.HasPrefix(o.CityCode, TestPrefix) {
		return Options{}, fmt.Errorf("seed: 生产种子禁止使用 %s 前缀的城市编码 %q（测试数据请使用 --test/--env=test）", TestPrefix, o.CityCode)
	}
	return o, nil
}

func validateCityCode(code string) error {
	if len(code) == 0 || len(code) > 32 {
		return fmt.Errorf("seed: 城市编码长度须为 1-32: %q", code)
	}
	for _, r := range code {
		if !((r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-') {
			return fmt.Errorf("seed: 城市编码仅允许字母、数字、下划线与连字符: %q", code)
		}
	}
	return nil
}

func validatePassword(password, envName, username string) error {
	if password == "" {
		return fmt.Errorf("seed: 创建管理员身份 %s 需要初始密码，请设置环境变量 %s（明文不落库、不打印）", username, envName)
	}
	if len(password) > maxPasswordBytes {
		return fmt.Errorf("seed: %s 长度超过 bcrypt 上限 %d 字节", envName, maxPasswordBytes)
	}
	return nil
}

type credential struct {
	Algo         string `json:"algo"`
	Cost         int    `json:"cost"`
	PasswordHash string `json:"password_hash"`
}

type seeder struct {
	ctx  context.Context
	tx   *gorm.DB
	now  time.Time
	opts Options
	res  *Result
}

// Run 在单个数据库事务内幂等写入种子数据（按自然键）。已有记录保持不变；仅当本轮有新创建记录时写一条审计。
func Run(ctx context.Context, gdb *gorm.DB, opts Options) (*Result, error) {
	if gdb == nil {
		return nil, errors.New("seed: 数据库连接未初始化")
	}
	o, err := opts.Normalize()
	if err != nil {
		return nil, err
	}
	now := o.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	now = now.UTC().Truncate(time.Millisecond)

	res := &Result{Mode: o.Mode, Entities: make(map[string]EntityCount, len(EntityOrder))}
	for _, e := range EntityOrder {
		res.Entities[e] = EntityCount{}
	}

	err = db.WithTx(ctx, gdb, func(tx *gorm.DB) error {
		tctx := db.TxContext(ctx, tx)
		s := &seeder{ctx: tctx, tx: tx, now: now, opts: o, res: res}
		if err := s.run(); err != nil {
			return err
		}
		if res.CreatedTotal() > 0 {
			return s.writeAudit()
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (s *seeder) run() error {
	platformName := s.opts.PlatformName
	cityCode := s.opts.CityCode
	cityName := DefaultCityName
	merchantName := DefaultMerchantName
	platformAdminUser := PlatformAdminUsername
	merchantAdminUser := MerchantAdminUsername
	if s.opts.Mode == ModeTest {
		platformName = TestPrefix + platformName
		cityCode = TestCityCode
		cityName = TestCityName
		merchantName = TestMerchantName
		platformAdminUser = TestPlatformAdminUsername
		merchantAdminUser = TestMerchantAdminUsername
	}

	platformID, err := s.ensurePlatform(platformName)
	if err != nil {
		return err
	}
	cityID, err := s.ensureCity(platformID, cityCode, cityName)
	if err != nil {
		return err
	}
	platformAdminID, err := s.ensurePasswordUser(platformAdminUser, "平台运营管理员", s.opts.PlatformAdminPassword, EnvPlatformAdminPassword)
	if err != nil {
		return err
	}
	merchantAdminID, err := s.ensurePasswordUser(merchantAdminUser, "商户管理员", s.opts.MerchantAdminPassword, EnvMerchantAdminPassword)
	if err != nil {
		return err
	}
	merchantID, err := s.ensureMerchant(platformID, cityID, merchantAdminID, merchantName)
	if err != nil {
		return err
	}
	if err := s.ensureGrant(platformAdminID, rolePlatformAdmin, scopePlatform, "", nil); err != nil {
		return err
	}
	if err := s.ensureGrant(merchantAdminID, roleMerchantOwner, scopeMerchant, merchantID, defaultMerchantOwnerPermissions); err != nil {
		return err
	}

	// 平台级 feature_flag 的 scope_id 固定为空串（无法按平台隔离），仅生产种子写入；测试种子保持 0 条。
	if s.opts.Mode == ModeProd {
		for _, f := range firstPhaseFlags {
			if err := s.ensureFlag(scopePlatform, "", f.key, f.enabled); err != nil {
				return err
			}
		}
		// 首期费率：660 分/有效营业日（fee_type=saas_day_fee，version=1，active）。
		if err := s.ensureTariff(platformID); err != nil {
			return err
		}
		// 首期试点白名单：放行首期城市与首期商户入口（pilot.whitelist_only=true 时生效）。
		if err := s.ensurePilotWhitelist("city", cityID, DefaultPilotWhitelistNote); err != nil {
			return err
		}
		if err := s.ensurePilotWhitelist("merchant", merchantID, DefaultPilotWhitelistNote); err != nil {
			return err
		}
	}

	s.res.PlatformID = platformID
	s.res.CityID = cityID
	s.res.MerchantID = merchantID
	return nil
}

func (s *seeder) count(entity string, created bool) {
	c := s.res.Entities[entity]
	if created {
		c.Created++
	} else {
		c.Existing++
	}
	s.res.Entities[entity] = c
}

type idRow struct {
	ID string `gorm:"column:id"`
}

func (s *seeder) ensurePlatform(name string) (string, error) {
	var row idRow
	res := s.tx.Raw("SELECT `id` FROM `platform` WHERE `name` = ? ORDER BY `created_at` ASC LIMIT 1 FOR UPDATE", name).Scan(&row)
	if res.Error != nil {
		return "", fmt.Errorf("seed: 查询平台失败: %w", res.Error)
	}
	if res.RowsAffected > 0 && row.ID != "" {
		s.count(EntityPlatform, false)
		return row.ID, nil
	}
	id := idgen.NewAt(s.now, nil)
	if err := s.tx.Exec(
		"INSERT INTO `platform` (`id`, `name`, `status`, `settings_json`, `created_at`, `updated_at`) VALUES (?, ?, 'active', NULL, ?, ?)",
		id, name, s.now, s.now,
	).Error; err != nil {
		return "", fmt.Errorf("seed: 创建平台失败: %w", err)
	}
	s.count(EntityPlatform, true)
	return id, nil
}

func (s *seeder) ensureCity(platformID, code, name string) (string, error) {
	var row idRow
	res := s.tx.Raw(
		"SELECT `id` FROM `city` WHERE `platform_id` = ? AND `code` = ? FOR UPDATE", platformID, code,
	).Scan(&row)
	if res.Error != nil {
		return "", fmt.Errorf("seed: 查询城市失败: %w", res.Error)
	}
	if res.RowsAffected > 0 && row.ID != "" {
		s.count(EntityCity, false)
		return row.ID, nil
	}
	id := idgen.NewAt(s.now, nil)
	if err := s.tx.Exec(
		"INSERT INTO `city` (`id`, `platform_id`, `code`, `name`, `timezone`, `status`, `business_day_cutoff_hours`, `config_json`, `created_at`, `updated_at`) "+
			"VALUES (?, ?, ?, ?, ?, 'active', ?, NULL, ?, ?)",
		id, platformID, code, name, DefaultCityTimezone, DefaultBusinessDayCutoffHours, s.now, s.now,
	).Error; err != nil {
		return "", fmt.Errorf("seed: 创建城市失败: %w", err)
	}
	s.count(EntityCity, true)
	return id, nil
}

// ensureMerchant 以 (platform_id, city_id, name) 为自然键幂等创建商户，owner 为商户管理员。
func (s *seeder) ensureMerchant(platformID, cityID, ownerUserID, name string) (string, error) {
	var row idRow
	res := s.tx.Raw(
		"SELECT `id` FROM `merchant` WHERE `platform_id` = ? AND `city_id` = ? AND `name` = ? ORDER BY `created_at` ASC LIMIT 1 FOR UPDATE",
		platformID, cityID, name,
	).Scan(&row)
	if res.Error != nil {
		return "", fmt.Errorf("seed: 查询商户失败: %w", res.Error)
	}
	if res.RowsAffected > 0 && row.ID != "" {
		s.count(EntityMerchant, false)
		return row.ID, nil
	}
	id := idgen.NewAt(s.now, nil)
	if err := s.tx.Exec(
		"INSERT INTO `merchant` (`id`, `platform_id`, `city_id`, `owner_user_id`, `name`, `status`, `onboarded_at`, `created_at`, `updated_at`) "+
			"VALUES (?, ?, ?, ?, ?, 'active', ?, ?, ?)",
		id, platformID, cityID, ownerUserID, name, s.now, s.now, s.now,
	).Error; err != nil {
		return "", fmt.Errorf("seed: 创建商户失败: %w", err)
	}
	s.count(EntityMerchant, true)
	return id, nil
}

// ensurePasswordUser 以 user_identity(provider=password, app_id=”, external_subject=username) 为自然键幂等创建用户与密码身份。
func (s *seeder) ensurePasswordUser(username, displayName, password, envName string) (string, error) {
	var row idRow
	res := s.tx.Raw(
		"SELECT `user_id` AS `id` FROM `user_identity` WHERE `provider` = ? AND `app_id` = '' AND `external_subject` = ? FOR UPDATE",
		identityProviderPassword, username,
	).Scan(&row)
	if res.Error != nil {
		return "", fmt.Errorf("seed: 查询用户身份失败: %w", res.Error)
	}
	if res.RowsAffected > 0 && row.ID != "" {
		s.count(EntityUser, false)
		s.count(EntityUserIdentity, false)
		return row.ID, nil
	}
	if err := validatePassword(password, envName, username); err != nil {
		return "", err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
	if err != nil {
		return "", fmt.Errorf("seed: 生成 %s 密码哈希失败", username)
	}
	credRaw, err := json.Marshal(credential{Algo: "bcrypt", Cost: bcryptCost, PasswordHash: string(hash)})
	if err != nil {
		return "", fmt.Errorf("seed: 序列化 %s 凭据失败: %w", username, err)
	}

	userID := idgen.NewAt(s.now, nil)
	identityID := idgen.NewAt(s.now, nil)
	if err := s.tx.Exec(
		"INSERT INTO `user` (`id`, `status`, `display_name`, `created_at`, `updated_at`) VALUES (?, 'active', ?, ?, ?)",
		userID, displayName, s.now, s.now,
	).Error; err != nil {
		return "", fmt.Errorf("seed: 创建用户 %s 失败: %w", username, err)
	}
	if err := s.tx.Exec(
		"INSERT INTO `user_identity` (`id`, `user_id`, `provider`, `app_id`, `external_subject`, `union_id`, `credential_json`, `created_at`, `updated_at`) "+
			"VALUES (?, ?, ?, '', ?, NULL, ?, ?, ?)",
		identityID, userID, identityProviderPassword, username, string(credRaw), s.now, s.now,
	).Error; err != nil {
		return "", fmt.Errorf("seed: 创建用户身份 %s 失败: %w", username, err)
	}
	s.count(EntityUser, true)
	s.count(EntityUserIdentity, true)
	return userID, nil
}

// ensureGrant 以 (user_id, role, scope_type, scope_id, status=active) 为自然键幂等创建角色授权。
func (s *seeder) ensureGrant(userID, role, scopeType, scopeID string, permissions []string) error {
	var row idRow
	res := s.tx.Raw(
		"SELECT `id` FROM `role_grant` WHERE `user_id` = ? AND `role` = ? AND `scope_type` = ? AND `scope_id` = ? AND `status` = 'active' FOR UPDATE",
		userID, role, scopeType, scopeID,
	).Scan(&row)
	if res.Error != nil {
		return fmt.Errorf("seed: 查询角色授权失败: %w", res.Error)
	}
	if res.RowsAffected > 0 && row.ID != "" {
		s.count(EntityRoleGrant, false)
		return nil
	}
	var perms any
	if len(permissions) > 0 {
		raw, err := json.Marshal(permissions)
		if err != nil {
			return fmt.Errorf("seed: 序列化授权权限失败: %w", err)
		}
		perms = string(raw)
	}
	id := idgen.NewAt(s.now, nil)
	if err := s.tx.Exec(
		"INSERT INTO `role_grant` (`id`, `user_id`, `role`, `scope_type`, `scope_id`, `status`, `permissions_json`, `reason`, `granted_at`, `created_at`, `updated_at`) "+
			"VALUES (?, ?, ?, ?, ?, 'active', ?, ?, ?, ?, ?)",
		id, userID, role, scopeType, scopeID, perms, "种子初始化", s.now, s.now, s.now,
	).Error; err != nil {
		return fmt.Errorf("seed: 创建角色授权失败: %w", err)
	}
	s.count(EntityRoleGrant, true)
	return nil
}

// ensureFlag 以 (scope_type, scope_id, feature_key) 为自然键幂等创建平台级功能开关。
func (s *seeder) ensureFlag(scopeType, scopeID, key string, enabled bool) error {
	if !featureflag.IsKnown(key) {
		return fmt.Errorf("seed: 未知功能开关键 %q", key)
	}
	var row idRow
	res := s.tx.Raw(
		"SELECT `id` FROM `feature_flag` WHERE `scope_type` = ? AND `scope_id` = ? AND `feature_key` = ? FOR UPDATE",
		scopeType, scopeID, key,
	).Scan(&row)
	if res.Error != nil {
		return fmt.Errorf("seed: 查询功能开关失败: %w", res.Error)
	}
	if res.RowsAffected > 0 && row.ID != "" {
		s.count(EntityFeatureFlag, false)
		return nil
	}
	enabledVal := 0
	if enabled {
		enabledVal = 1
	}
	id := idgen.NewAt(s.now, nil)
	if err := s.tx.Exec(
		"INSERT INTO `feature_flag` (`id`, `scope_type`, `scope_id`, `feature_key`, `enabled`, `killed`, `config_json`, `config_version`, `updated_by`, `created_at`, `updated_at`) "+
			"VALUES (?, ?, ?, ?, ?, 0, NULL, 1, NULL, ?, ?)",
		id, scopeType, scopeID, key, enabledVal, s.now, s.now,
	).Error; err != nil {
		return fmt.Errorf("seed: 创建功能开关 %s 失败: %w", key, err)
	}
	s.count(EntityFeatureFlag, true)
	return nil
}

// ensureTariff 以 (platform_id, fee_type, version) 为自然键幂等创建首期费率版本。
// 已存在记录保持不变（不回写运营调整后的费率/状态）。
func (s *seeder) ensureTariff(platformID string) error {
	var row idRow
	res := s.tx.Raw(
		"SELECT `id` FROM `tariff_version` WHERE `platform_id` = ? AND `fee_type` = ? AND `version` = ? FOR UPDATE",
		platformID, FeeTypeSaaSDayFee, DefaultTariffVersion,
	).Scan(&row)
	if res.Error != nil {
		return fmt.Errorf("seed: 查询费率版本失败: %w", res.Error)
	}
	if res.RowsAffected > 0 && row.ID != "" {
		s.count(EntityTariffVersion, false)
		return nil
	}
	id := idgen.NewAt(s.now, nil)
	if err := s.tx.Exec(
		"INSERT INTO `tariff_version` (`id`, `platform_id`, `fee_type`, `version`, `amount_fen`, `ratio_bp`, `effective_from`, `effective_to`, `status`, `created_at`, `updated_at`) "+
			"VALUES (?, ?, ?, ?, ?, 0, ?, NULL, 'active', ?, ?)",
		id, platformID, FeeTypeSaaSDayFee, DefaultTariffVersion, DefaultSaaSDayFeeFen, s.now, s.now, s.now,
	).Error; err != nil {
		return fmt.Errorf("seed: 创建费率版本失败: %w", err)
	}
	s.count(EntityTariffVersion, true)
	return nil
}

// ensurePilotWhitelist 以 (scope_type, scope_id) 为自然键幂等创建试点白名单条目。
// 已存在记录保持不变（不回写运营停用后的状态）。
func (s *seeder) ensurePilotWhitelist(scopeType, scopeID, note string) error {
	var row idRow
	res := s.tx.Raw(
		"SELECT `id` FROM `pilot_whitelist` WHERE `scope_type` = ? AND `scope_id` = ? FOR UPDATE",
		scopeType, scopeID,
	).Scan(&row)
	if res.Error != nil {
		return fmt.Errorf("seed: 查询试点白名单失败: %w", res.Error)
	}
	if res.RowsAffected > 0 && row.ID != "" {
		s.count(EntityPilotWhitelist, false)
		return nil
	}
	id := idgen.NewAt(s.now, nil)
	if err := s.tx.Exec(
		"INSERT INTO `pilot_whitelist` (`id`, `scope_type`, `scope_id`, `status`, `enabled`, `expires_at`, `note`, `added_by`, `created_at`, `updated_at`) "+
			"VALUES (?, ?, ?, 'active', 1, NULL, ?, NULL, ?, ?)",
		id, scopeType, scopeID, note, s.now, s.now,
	).Error; err != nil {
		return fmt.Errorf("seed: 创建试点白名单 %s/%s 失败: %w", scopeType, scopeID, err)
	}
	s.count(EntityPilotWhitelist, true)
	return nil
}

func (s *seeder) writeAudit() error {
	after := map[string]any{
		"mode":         string(s.opts.Mode),
		"platform_id":  s.res.PlatformID,
		"city_id":      s.res.CityID,
		"merchant_id":  s.res.MerchantID,
		"created":      s.res.CreatedTotal(),
		"created_keys": s.createdEntities(),
	}
	err := audit.Record(s.ctx, s.tx, audit.Event{
		ActorType:  audit.ActorTypeSystem,
		Action:     "seed.apply",
		TargetType: "seed",
		TargetID:   string(s.opts.Mode),
		After:      after,
	})
	if err != nil {
		return fmt.Errorf("seed: 写入审计日志失败: %w", err)
	}
	s.res.AuditWritten = true
	return nil
}

func (s *seeder) createdEntities() map[string]int {
	out := map[string]int{}
	for _, e := range EntityOrder {
		if c := s.res.Entities[e]; c.Created > 0 {
			out[e] = c.Created
		}
	}
	return out
}
