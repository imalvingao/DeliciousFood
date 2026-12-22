package channel

import (
	"context"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/channel/adapter"
	"github.com/imalvingao/DeliciousFood/services/api/internal/channel/adapters/douyin"
	"github.com/imalvingao/DeliciousFood/services/api/internal/channel/adapters/kuaishou"
	"github.com/imalvingao/DeliciousFood/services/api/internal/channel/adapters/meituan"
	"github.com/imalvingao/DeliciousFood/services/api/internal/channel/adapters/mock"
	"github.com/imalvingao/DeliciousFood/services/api/internal/channel/adapters/wechat"
	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
	"github.com/imalvingao/DeliciousFood/services/api/internal/ops"
	"github.com/imalvingao/DeliciousFood/services/api/internal/payment"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/audit"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/clock"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/dberr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/featureflag"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/idgen"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/storage"
	"github.com/imalvingao/DeliciousFood/services/api/internal/user"
)

// AccessResolver 解析平台管理员与商户范围授权（由 *user.Service 实现）。
type AccessResolver interface {
	AuthorizePlatformAdmin(ctx context.Context, userID string) error
	ResolveMerchantAccess(ctx context.Context, userID string) (*user.MerchantAccess, error)
}

// CityAccessResolver 解析城市运营/代理访问范围（由 *ops.Service 实现）。
type CityAccessResolver interface {
	ResolveAccess(ctx context.Context, userID string) (*ops.Access, error)
}

// Options 是渠道域依赖选项。
type Options struct {
	Flags         *featureflag.Resolver
	Access        AccessResolver
	CityAccess    CityAccessResolver
	ShareSecret   string
	PublicBaseURL string
	WeChatConfig  payment.WechatConfig
	// Adapters 可注入自定义适配器集合（测试用）；为空时使用 5 个内置适配器。
	Adapters []adapter.ChannelAdapter
}

// Actor 是执行写操作的主体信息。
type Actor struct {
	UserID    string
	Role      string
	RequestID string
	IP        string
}

func (a Actor) event(scopeType, scopeID, action, targetType, targetID string, before, after any) audit.Event {
	role := a.Role
	if role == "" {
		role = "system"
	}
	return audit.Event{
		ActorID: a.UserID, ActorType: audit.ActorTypeUser, ActorRole: role,
		ScopeType: scopeType, ScopeID: scopeID, Action: action,
		TargetType: targetType, TargetID: targetID, Before: before, After: after,
		RequestID: a.RequestID, IP: a.IP,
	}
}

// Caller 是当前会话调用者在渠道域的授权上下文（仅来自服务端 DB 授权）。
type Caller struct {
	UserID        string
	SessionRole   string
	PlatformAdmin bool
	PlatformID    string
	Merchant      *user.MerchantAccess
	City          *ops.Access
	CityIDs       []string
	CityRole      string
	AgentID       string
}

// HasCity 判断调用者是否可访问指定城市。
func (c *Caller) HasCity(cityID string) bool {
	if c == nil {
		return false
	}
	if c.PlatformAdmin {
		return true
	}
	for _, id := range c.CityIDs {
		if id == cityID {
			return true
		}
	}
	return false
}

// IsCityRole 判断调用者是否为城市运营/代理（非平台管理员）。
func (c *Caller) IsCityRole() bool {
	return c != nil && c.City != nil && (c.CityRole == ops.RoleCityOperator || c.CityRole == ops.RoleCityAgent)
}

func (c *Caller) hasContentPermission() bool {
	return c != nil && c.Merchant != nil && hasContentPermission(c.Merchant)
}

func hasContentPermission(a *user.MerchantAccess) bool {
	if a == nil {
		return false
	}
	if a.IsOwner() {
		return true
	}
	for _, p := range a.Permissions {
		if p == user.PermContentPublish {
			return true
		}
	}
	return false
}

// Service 是渠道矩阵与分发领域服务。
type Service struct {
	repo         *Repo
	gdb          *gorm.DB
	clk          clock.Clock
	flags        *featureflag.Resolver
	access       AccessResolver
	cityAccess   CityAccessResolver
	adapters     map[string]adapter.ChannelAdapter
	adapterOrder []string
	shareSecret  string
	publicBase   string
}

// NewDefaultAdapters 按统一配置构造 5 个内置渠道适配器。
func NewDefaultAdapters(wechatCfg payment.WechatConfig) []adapter.ChannelAdapter {
	return []adapter.ChannelAdapter{
		mock.New(),
		wechat.New(wechat.Config{
			AppID: wechatCfg.AppID, AppSecret: wechatCfg.AppSecret,
			MchID: wechatCfg.MchID, APIV3Key: wechatCfg.APIV3Key,
		}),
		douyin.New(),
		kuaishou.New(),
		meituan.New(),
	}
}

// NewService 构造渠道域服务。
func NewService(repo *Repo, gdb *gorm.DB, clk clock.Clock, opts Options) *Service {
	if clk == nil {
		clk = clock.System{}
	}
	if repo == nil && gdb != nil {
		repo = NewRepo(gdb)
	}
	adapters := opts.Adapters
	if len(adapters) == 0 {
		adapters = NewDefaultAdapters(opts.WeChatConfig)
	}
	s := &Service{
		repo: repo, gdb: gdb, clk: clk,
		flags: opts.Flags, access: opts.Access, cityAccess: opts.CityAccess,
		adapters:     make(map[string]adapter.ChannelAdapter, len(adapters)),
		adapterOrder: make([]string, 0, len(adapters)),
		shareSecret:  strings.TrimSpace(opts.ShareSecret),
		publicBase:   strings.TrimRight(strings.TrimSpace(opts.PublicBaseURL), "/"),
	}
	if s.shareSecret == "" {
		s.shareSecret = "deliciousfood-dev-share-token-secret"
	}
	for _, a := range adapters {
		if a == nil || strings.TrimSpace(a.Provider()) == "" {
			continue
		}
		s.adapters[a.Provider()] = a
		s.adapterOrder = append(s.adapterOrder, a.Provider())
	}
	return s
}

func (s *Service) now() time.Time { return s.clk.Now().UTC() }

func (s *Service) withTx(ctx context.Context, fn func(tx *gorm.DB) error) error {
	return db.WithTx(ctx, s.gdb, fn)
}

func dbErr(err error) *apperr.E {
	if err == nil {
		return nil
	}
	return dberr.Map(err, "", "")
}

func newID() string { return idgen.New() }

func truncateTarget(id string) string {
	if len(id) <= 64 {
		return id
	}
	return id[:64]
}

func truncateStr(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}

func marshalJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return b
}

func jsonUnmarshal(raw []byte, v any) error { return json.Unmarshal(raw, v) }

func parseStringArray(raw []byte) []string {
	if len(raw) == 0 {
		return []string{}
	}
	var out []string
	if err := json.Unmarshal(raw, &out); err != nil || out == nil {
		return []string{}
	}
	return out
}

func parseJSONMap(raw []byte) map[string]any {
	if len(raw) == 0 {
		return nil
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil
	}
	return out
}

func mergeJSONMap(existing []byte, updates map[string]any) []byte {
	out := parseJSONMap(existing)
	if out == nil {
		out = map[string]any{}
	}
	for k, v := range updates {
		out[k] = v
	}
	return marshalJSON(out)
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	u := t.UTC()
	return &u
}

func timePtrIf(t *time.Time) *time.Time {
	if t == nil || t.IsZero() {
		return nil
	}
	u := t.UTC()
	return &u
}

func strPtrCopy(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func (s *Service) externalFlagEnabled(ctx context.Context, scope featureflag.Scope) bool {
	if s.flags == nil {
		return true
	}
	return s.flags.Enabled(ctx, scope, featureflag.ChannelExternal)
}

func (s *Service) featureEnabled(ctx context.Context, scope featureflag.Scope, key string) bool {
	if s.flags == nil {
		return true
	}
	return s.flags.Enabled(ctx, scope, key)
}

func callerScope(c *Caller) featureflag.Scope {
	sc := featureflag.Scope{}
	if c != nil {
		if c.Merchant != nil {
			sc.MerchantID = c.Merchant.MerchantID
		}
		if len(c.CityIDs) > 0 {
			sc.CityID = c.CityIDs[0]
		}
	}
	return sc
}

func (s *Service) requireExternalAllowed(ctx context.Context, ch *ChannelRow, scope featureflag.Scope) *apperr.E {
	if ch == nil || !ch.IsExternal {
		return nil
	}
	if !s.externalFlagEnabled(ctx, scope) {
		return apperr.FeatureDisabled(featureflag.ChannelExternal, "外部渠道当前未开放")
	}
	return nil
}

// ---- 调用者上下文解析 ----

// ResolveCaller 以 DB 授权为权威解析当前会话用户在渠道域的身份（平台管理员/商户/城市角色可叠加）。
func (s *Service) ResolveCaller(ctx context.Context, userID, sessionRole string) (*Caller, *apperr.E) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, apperr.Unauthenticated("缺少认证令牌")
	}
	c := &Caller{UserID: userID, SessionRole: sessionRole}
	if s.access != nil {
		if err := s.access.AuthorizePlatformAdmin(ctx, userID); err == nil {
			c.PlatformAdmin = true
		}
		if ma, err := s.access.ResolveMerchantAccess(ctx, userID); err == nil && ma != nil && ma.MerchantID != "" {
			c.Merchant = ma
		}
	}
	if s.cityAccess != nil {
		if ac, err := s.cityAccess.ResolveAccess(ctx, userID); err == nil && ac != nil {
			c.City = ac
			c.CityIDs = append([]string(nil), ac.CityIDs...)
			c.CityRole = ac.Role
			c.AgentID = ac.AgentID
			if ac.PlatformAdmin {
				c.PlatformAdmin = true
			}
			if c.PlatformID == "" {
				c.PlatformID = ac.PlatformID
			}
		}
	}
	if c.PlatformAdmin && strings.TrimSpace(c.PlatformID) == "" && s.repo != nil {
		pid, err := s.repo.FirstPlatformID(ctx)
		if err != nil {
			return nil, dbErr(err)
		}
		c.PlatformID = pid
	}
	if !c.PlatformAdmin && c.Merchant == nil && c.City == nil {
		return nil, apperr.Forbidden("没有操作权限")
	}
	return c, nil
}

func apiOwnerTypeFromDB(ownerType string, meta []byte) string {
	switch ownerType {
	case OwnerTypePlatform:
		return APIOwnerPlatform
	case OwnerTypeMerchant:
		return APIOwnerMerchant
	case OwnerTypeCity:
		if v, ok := parseJSONMap(meta)["owner_api_type"].(string); ok {
			if v == APIOwnerCityAgent || v == APIOwnerCityOperator {
				return v
			}
		}
		return APIOwnerCityOperator
	default:
		return ownerType
	}
}

// ---- 渠道能力矩阵 ----

func parseDBCapabilities(raw []byte) adapter.Capabilities {
	out := adapter.Capabilities{}
	var m map[string]struct {
		Status string `json:"status"`
		Notes  string `json:"notes"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return out
	}
	for k, v := range m {
		out[k] = adapter.CapabilityInfo{Status: adapter.CapabilityStatus(v.Status), Notes: v.Notes}
	}
	return out
}

func (s *Service) capabilitiesFor(ch ChannelRow) adapter.Capabilities {
	if a, ok := s.adapters[ch.Provider]; ok {
		return a.Capabilities()
	}
	caps := parseDBCapabilities(ch.CapabilitiesJSON)
	// 补齐缺失键为 unsupported，避免虚假声明。
	for _, name := range adapter.CapabilityNames() {
		if info, ok := caps[name]; !ok || !info.Status.Valid() {
			caps[name] = adapter.CapabilityInfo{Status: adapter.StatusUnsupported, Notes: "渠道能力未登记"}
		}
	}
	return caps
}

func buildCapabilityDTO(ch ChannelRow, caps adapter.Capabilities, externalEnabled bool) httpapi.ChannelCapability {
	var dto httpapi.ChannelCapability
	dto.Code = ch.Provider
	provider := ch.Provider
	dto.Provider = &provider
	dto.Name = ch.Name
	ext := ch.IsExternal
	dto.IsExternal = &ext

	details := make(map[string]httpapi.ChannelCapabilityDetail, len(adapter.CapabilityNames()))
	usableLogin := caps.Usable(adapter.CapabilityLogin)
	usablePayment := caps.Usable(adapter.CapabilityPayment)
	usablePublish := caps.Usable(adapter.CapabilityPublish)
	usableShare := caps.Usable(adapter.CapabilityShare)
	for _, name := range adapter.CapabilityNames() {
		info := caps[name]
		if !info.Status.Valid() {
			info = adapter.CapabilityInfo{Status: adapter.StatusUnsupported, Notes: "渠道能力未登记"}
		}
		detail := httpapi.ChannelCapabilityDetail{Status: httpapi.ChannelCapabilityDetailStatus(info.Status)}
		if strings.TrimSpace(info.Notes) != "" {
			notes := info.Notes
			detail.Notes = &notes
		}
		details[name] = detail
	}
	dto.CapabilityDetails = &details
	// 旧版布尔能力字段仅由可用能力（sandbox/production）推导，不虚假声明成功。
	dto.Capabilities.Login = usableLogin
	dto.Capabilities.Bind = usableLogin
	dto.Capabilities.Payment = usablePayment
	dto.Capabilities.Booking = usablePayment
	dto.Capabilities.ContentPublish = usablePublish
	dto.Capabilities.Distribution = usablePublish || usableShare

	active := ch.Status == ChannelStatusActive
	enabled := active && (!ch.IsExternal || externalEnabled) && caps.HasUsable()
	dto.Enabled = enabled
	switch {
	case !active:
		dto.Status = httpapi.ChannelStatusInactive
	case !enabled:
		dto.Status = httpapi.ChannelStatusDisabled
	default:
		dto.Status = httpapi.ChannelStatusActive
	}
	var note string
	switch {
	case ch.IsExternal && !externalEnabled:
		note = "外部渠道受功能开关 channel.external 控制，当前未开放"
	case active && !caps.HasUsable():
		note = "渠道暂无可用能力（未授权或不支持）"
	}
	if note != "" {
		dto.Note = &note
	}
	return dto
}

// ListChannels 返回公开渠道能力矩阵（不因 channel.external 关闭被拦截）。
func (s *Service) ListChannels(ctx context.Context) ([]httpapi.ChannelCapability, *apperr.E) {
	rows, err := s.repo.ListChannels(ctx)
	if err != nil {
		return nil, dbErr(err)
	}
	externalEnabled := s.externalFlagEnabled(ctx, featureflag.Scope{})
	out := make([]httpapi.ChannelCapability, 0, len(rows))
	for _, ch := range rows {
		caps := s.capabilitiesFor(ch)
		out = append(out, buildCapabilityDTO(ch, caps, externalEnabled))
	}
	return out, nil
}

// ---- 渠道账号 ----

// AccountListFilter 是账号列表查询条件。
type AccountListFilter struct {
	Page      Page
	OwnerType string
	OwnerID   string
}

// Page 是服务层分页参数（已校验）。
type Page struct {
	Page     int
	PageSize int
}

// Offset 返回 SQL OFFSET。
func (p Page) Offset() int { return (p.Page - 1) * p.PageSize }

// Limit 返回 SQL LIMIT。
func (p Page) Limit() int { return p.PageSize }

func validAPIOwnerType(t string) bool {
	switch t {
	case APIOwnerPlatform, APIOwnerMerchant, APIOwnerCityOperator, APIOwnerCityAgent:
		return true
	default:
		return false
	}
}

// ListAccounts 按调用者授权范围查询渠道账号。
func (s *Service) ListAccounts(ctx context.Context, caller *Caller, f AccountListFilter) ([]ChannelAccountRow, int64, *apperr.E) {
	if caller == nil {
		return nil, 0, apperr.Forbidden("没有操作权限")
	}
	if f.OwnerType != "" && !validAPIOwnerType(f.OwnerType) {
		return nil, 0, apperr.Validation("owner_type 非法")
	}
	rf := ChannelAccountFilter{Offset: f.Page.Offset(), Limit: f.Page.Limit()}
	switch {
	case caller.PlatformAdmin:
		rf.AllowAll = true
		applyAccountAPIFilter(&rf, f.OwnerType, f.OwnerID)
	case caller.Merchant != nil:
		// 商户仅能查看本商户账号；筛选其他归属返回空页。
		if f.OwnerType != "" && f.OwnerType != APIOwnerMerchant {
			return []ChannelAccountRow{}, 0, nil
		}
		if f.OwnerID != "" && f.OwnerID != caller.Merchant.MerchantID {
			return []ChannelAccountRow{}, 0, nil
		}
		rf.OwnerType = OwnerTypeMerchant
		rf.OwnerIDs = []string{caller.Merchant.MerchantID}
	case caller.City != nil:
		if f.OwnerType != "" && f.OwnerType != APIOwnerCityOperator && f.OwnerType != APIOwnerCityAgent {
			return []ChannelAccountRow{}, 0, nil
		}
		if f.OwnerID != "" && !caller.HasCity(f.OwnerID) {
			return []ChannelAccountRow{}, 0, nil
		}
		rf.OwnerType = OwnerTypeCity
		rf.OwnerIDs = append([]string(nil), caller.CityIDs...)
		if f.OwnerType == APIOwnerCityOperator || f.OwnerType == APIOwnerCityAgent {
			rf.APIType = f.OwnerType
		}
		if f.OwnerID != "" {
			rf.OwnerIDs = []string{f.OwnerID}
		}
	default:
		return nil, 0, apperr.Forbidden("没有操作权限")
	}
	// 城市角色按角色隔离账号类型（除平台管理员外）。
	if caller.IsCityRole() && rf.APIType == "" && f.OwnerType == "" {
		rf.APIType = caller.CityRole
	}
	rows, total, err := s.repo.ListChannelAccounts(ctx, rf)
	if err != nil {
		return nil, 0, dbErr(err)
	}
	return rows, total, nil
}

func applyAccountAPIFilter(rf *ChannelAccountFilter, ownerType, ownerID string) {
	switch ownerType {
	case APIOwnerPlatform:
		rf.OwnerType = OwnerTypePlatform
	case APIOwnerMerchant:
		rf.OwnerType = OwnerTypeMerchant
	case APIOwnerCityOperator, APIOwnerCityAgent:
		rf.OwnerType = OwnerTypeCity
		rf.APIType = ownerType
	}
	if ownerID != "" {
		rf.OwnerIDs = []string{ownerID}
	}
}

// ListMerchantAccounts 商户侧账号列表（仅本商户）。
func (s *Service) ListMerchantAccounts(ctx context.Context, caller *Caller, page Page) ([]ChannelAccountRow, int64, *apperr.E) {
	if caller == nil || caller.Merchant == nil {
		return nil, 0, apperr.Forbidden("没有操作权限")
	}
	return s.ListAccounts(ctx, caller, AccountListFilter{Page: page})
}

// ListAgentAccounts 城市官方账号列表（按授权城市；平台管理员可见全部城市账号）。
func (s *Service) ListAgentAccounts(ctx context.Context, caller *Caller, page Page) ([]ChannelAccountRow, int64, *apperr.E) {
	if caller == nil {
		return nil, 0, apperr.Forbidden("没有操作权限")
	}
	if !caller.PlatformAdmin && caller.City == nil {
		return nil, 0, apperr.Forbidden("没有操作权限")
	}
	rf := ChannelAccountFilter{OwnerType: OwnerTypeCity, Offset: page.Offset(), Limit: page.Limit()}
	if !caller.PlatformAdmin {
		rf.OwnerIDs = append([]string(nil), caller.CityIDs...)
		if caller.IsCityRole() {
			rf.APIType = caller.CityRole
		}
	}
	rows, total, err := s.repo.ListChannelAccounts(ctx, rf)
	if err != nil {
		return nil, 0, dbErr(err)
	}
	return rows, total, nil
}

// AccountUpsertInput 是登记渠道账号输入（owner_type/owner_id 缺省时按会话授权推断）。
type AccountUpsertInput struct {
	ChannelCode       string
	DisplayName       string
	ExternalAccountID string
	AccessTokenRef    string
	RefreshTokenRef   string
	ExpiresAt         *time.Time
	OwnerType         string
	OwnerID           string
}

func runeLen(s string) int { return utf8.RuneCountInString(s) }

func (s *Service) resolveAccountOwner(ctx context.Context, caller *Caller, in AccountUpsertInput, forceOwner string) (dbType, dbOwnerID, apiType string, appErr *apperr.E) {
	if caller == nil {
		return "", "", "", apperr.Forbidden("没有操作权限")
	}
	reqType := strings.TrimSpace(in.OwnerType)
	reqID := strings.TrimSpace(in.OwnerID)
	if reqType != "" && !validAPIOwnerType(reqType) {
		return "", "", "", apperr.Validation("owner_type 非法")
	}
	switch forceOwner {
	case OwnerTypeMerchant:
		if caller.Merchant == nil {
			return "", "", "", apperr.Forbidden("没有操作权限")
		}
		if reqType != "" && reqType != APIOwnerMerchant {
			return "", "", "", apperr.Validation("商户渠道账号 owner_type 必须为 merchant")
		}
		mid := caller.Merchant.MerchantID
		if reqID != "" && reqID != mid {
			return "", "", "", apperr.Forbidden("不能为其他商户登记渠道账号")
		}
		return OwnerTypeMerchant, mid, APIOwnerMerchant, nil
	case OwnerTypeCity:
		if !caller.PlatformAdmin && caller.City == nil {
			return "", "", "", apperr.Forbidden("没有操作权限")
		}
		if reqType != "" && reqType != APIOwnerCityOperator && reqType != APIOwnerCityAgent {
			return "", "", "", apperr.Validation("城市渠道账号 owner_type 必须为 city_agent/city_operator")
		}
		api := reqType
		if !caller.PlatformAdmin {
			api = caller.CityRole
			if api != APIOwnerCityAgent && api != APIOwnerCityOperator {
				api = APIOwnerCityOperator
			}
			if reqType != "" && reqType != api {
				return "", "", "", apperr.Forbidden("无权登记该类型的城市渠道账号")
			}
		}
		if api == "" {
			api = APIOwnerCityOperator
		}
		cityID := reqID
		if cityID == "" {
			if len(caller.CityIDs) == 0 {
				return "", "", "", apperr.Forbidden("没有授权城市")
			}
			cityID = caller.CityIDs[0]
		}
		if !caller.PlatformAdmin && !caller.HasCity(cityID) {
			return "", "", "", apperr.Forbidden("不能为未授权城市登记渠道账号")
		}
		if caller.PlatformAdmin && !caller.HasCity(cityID) {
			// 平台管理员 CityIDs 覆盖全部城市；不在列表说明城市不存在。
			return "", "", "", apperr.NotFound("城市不存在")
		}
		city, err := s.repo.GetCityByID(ctx, cityID)
		if err != nil {
			return "", "", "", dbErr(err)
		}
		if city == nil || city.Status != "active" {
			return "", "", "", apperr.NotFound("城市不存在")
		}
		return OwnerTypeCity, cityID, api, nil
	}

	// 通用接口：显式 owner_type 或按会话授权推断。
	if reqType == "" {
		switch {
		case caller.PlatformAdmin:
			if caller.PlatformID == "" {
				return "", "", "", apperr.Internal("")
			}
			return OwnerTypePlatform, caller.PlatformID, APIOwnerPlatform, nil
		case caller.Merchant != nil:
			return OwnerTypeMerchant, caller.Merchant.MerchantID, APIOwnerMerchant, nil
		case caller.City != nil:
			if len(caller.CityIDs) == 0 {
				return "", "", "", apperr.Forbidden("没有授权城市")
			}
			api := caller.CityRole
			if api != APIOwnerCityAgent && api != APIOwnerCityOperator {
				api = APIOwnerCityOperator
			}
			return OwnerTypeCity, caller.CityIDs[0], api, nil
		default:
			return "", "", "", apperr.Forbidden("没有操作权限")
		}
	}
	switch reqType {
	case APIOwnerPlatform:
		if !caller.PlatformAdmin {
			return "", "", "", apperr.Forbidden("没有操作权限")
		}
		if reqID != "" && reqID != caller.PlatformID {
			return "", "", "", apperr.Forbidden("不能为其他平台登记渠道账号")
		}
		if caller.PlatformID == "" {
			return "", "", "", apperr.Internal("")
		}
		return OwnerTypePlatform, caller.PlatformID, APIOwnerPlatform, nil
	case APIOwnerMerchant:
		if caller.PlatformAdmin {
			if reqID == "" {
				return "", "", "", apperr.Validation("owner_id 不能为空")
			}
			m, err := s.repo.GetMerchantByID(ctx, reqID)
			if err != nil {
				return "", "", "", dbErr(err)
			}
			if m == nil || m.Status != "active" {
				return "", "", "", apperr.NotFound("商户不存在")
			}
			return OwnerTypeMerchant, reqID, APIOwnerMerchant, nil
		}
		if caller.Merchant == nil {
			return "", "", "", apperr.Forbidden("没有操作权限")
		}
		if reqID != "" && reqID != caller.Merchant.MerchantID {
			return "", "", "", apperr.Forbidden("不能为其他商户登记渠道账号")
		}
		return OwnerTypeMerchant, caller.Merchant.MerchantID, APIOwnerMerchant, nil
	case APIOwnerCityOperator, APIOwnerCityAgent:
		if !caller.PlatformAdmin && caller.City == nil {
			return "", "", "", apperr.Forbidden("没有操作权限")
		}
		api := reqType
		if !caller.PlatformAdmin {
			role := caller.CityRole
			if role != APIOwnerCityAgent && role != APIOwnerCityOperator {
				role = APIOwnerCityOperator
			}
			if reqType != role {
				return "", "", "", apperr.Forbidden("无权登记该类型的城市渠道账号")
			}
		}
		cityID := reqID
		if cityID == "" {
			if len(caller.CityIDs) == 0 {
				return "", "", "", apperr.Forbidden("没有授权城市")
			}
			cityID = caller.CityIDs[0]
		}
		if !caller.PlatformAdmin && !caller.HasCity(cityID) {
			return "", "", "", apperr.Forbidden("不能为未授权城市登记渠道账号")
		}
		if !caller.HasCity(cityID) {
			return "", "", "", apperr.NotFound("城市不存在")
		}
		city, err := s.repo.GetCityByID(ctx, cityID)
		if err != nil {
			return "", "", "", dbErr(err)
		}
		if city == nil || city.Status != "active" {
			return "", "", "", apperr.NotFound("城市不存在")
		}
		return OwnerTypeCity, cityID, api, nil
	default:
		return "", "", "", apperr.Validation("owner_type 非法")
	}
}

// CreateAccount 登记渠道账号（凭据仅保存引用；不落明文）。
func (s *Service) CreateAccount(ctx context.Context, caller *Caller, actor Actor, in AccountUpsertInput, forceOwner string) (*ChannelAccountRow, *apperr.E) {
	code := strings.TrimSpace(in.ChannelCode)
	if code == "" {
		return nil, apperr.Validation("channel_code 不能为空")
	}
	displayName := strings.TrimSpace(in.DisplayName)
	if displayName == "" {
		return nil, apperr.Validation("display_name 不能为空")
	}
	if runeLen(displayName) > 128 {
		return nil, apperr.Validation("display_name 过长")
	}
	extID := strings.TrimSpace(in.ExternalAccountID)
	if runeLen(extID) > 128 {
		return nil, apperr.Validation("external_account_id 过长")
	}
	accessRef := strings.TrimSpace(in.AccessTokenRef)
	refreshRef := strings.TrimSpace(in.RefreshTokenRef)
	if len(accessRef) > 255 || len(refreshRef) > 255 {
		return nil, apperr.Validation("凭据引用过长")
	}
	now := s.now()
	if in.ExpiresAt != nil && !in.ExpiresAt.After(now) {
		return nil, apperr.Validation("expires_at 必须晚于当前时间")
	}
	ch, err := s.repo.GetChannelByProvider(ctx, code)
	if err != nil {
		return nil, dbErr(err)
	}
	if ch == nil {
		return nil, apperr.NotFound("渠道不存在")
	}
	dbOwnerType, dbOwnerID, apiType, appErr := s.resolveAccountOwner(ctx, caller, in, forceOwner)
	if appErr != nil {
		return nil, appErr
	}
	if appErr := s.requireExternalAllowed(ctx, ch, callerScope(caller)); appErr != nil {
		return nil, appErr
	}
	existing, err := s.repo.GetChannelAccountByUnique(ctx, ch.ID, dbOwnerType, dbOwnerID, extID)
	if err != nil {
		return nil, dbErr(err)
	}
	if existing != nil {
		return nil, apperr.Conflict("相同归属与渠道侧账号的渠道账号已存在")
	}
	authStatus := AuthStatusUnauthorized
	status := AccountStatusPendingAuth
	var authorizedAt *time.Time
	if accessRef != "" {
		authStatus = AuthStatusAuthorized
		status = AccountStatusActive
		authorizedAt = timePtr(now)
	}
	meta := map[string]any{}
	if dbOwnerType == OwnerTypeCity {
		meta["owner_api_type"] = apiType
	}
	if refreshRef != "" {
		meta["refresh_token_ref"] = refreshRef
	}
	if in.ExpiresAt != nil {
		meta["expires_at"] = in.ExpiresAt.UTC().Format(time.RFC3339)
	}
	row := &ChannelAccountRow{
		ID: newID(), OwnerType: dbOwnerType, OwnerID: dbOwnerID, ChannelID: ch.ID,
		DisplayName: displayName, ExternalID: extID, AuthStatus: authStatus,
		CredentialMetaJSON: marshalJSON(meta), Status: status,
		CreatedBy: nilIfEmpty(actor.UserID), AuthorizedAt: authorizedAt,
		CreatedAt: now, UpdatedAt: now, ChannelCode: ch.Provider, ChannelName: ch.Name,
	}
	if accessRef != "" {
		row.CredentialRef = &accessRef
	}
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		if err := s.repo.InsertChannelAccount(ctx, row); err != nil {
			return err
		}
		ev := actor.event(dbOwnerType, dbOwnerID, "channel_account.create", "channel_account", row.ID, nil, map[string]any{
			"channel_code": ch.Provider, "owner_type": apiType, "owner_id": dbOwnerID,
			"display_name": displayName, "external_account_id": extID, "auth_status": authStatus, "status": status,
			"credential_ref_present": accessRef != "",
		})
		return audit.Record(ctx, tx, ev)
	})
	if txErr != nil {
		return nil, dbErr(txErr)
	}
	return row, nil
}

// CreateMerchantAccount 商户登记本商户渠道账号（ownerOnly 由路由/服务校验）。
func (s *Service) CreateMerchantAccount(ctx context.Context, caller *Caller, actor Actor, in AccountUpsertInput) (*ChannelAccountRow, *apperr.E) {
	if caller == nil || caller.Merchant == nil {
		return nil, apperr.Forbidden("没有操作权限")
	}
	if !caller.Merchant.IsOwner() {
		return nil, apperr.Forbidden("没有操作权限")
	}
	return s.CreateAccount(ctx, caller, actor, in, OwnerTypeMerchant)
}

// CreateAgentAccount 城市官方/代理登记城市渠道账号。
func (s *Service) CreateAgentAccount(ctx context.Context, caller *Caller, actor Actor, in AccountUpsertInput) (*ChannelAccountRow, *apperr.E) {
	if caller == nil || (!caller.PlatformAdmin && caller.City == nil) {
		return nil, apperr.Forbidden("没有操作权限")
	}
	return s.CreateAccount(ctx, caller, actor, in, OwnerTypeCity)
}

func (s *Service) canManageAccount(caller *Caller, row *ChannelAccountRow) *apperr.E {
	if caller == nil || row == nil {
		return apperr.Forbidden("没有操作权限")
	}
	if caller.PlatformAdmin {
		return nil
	}
	switch row.OwnerType {
	case OwnerTypeMerchant:
		if caller.Merchant == nil || caller.Merchant.MerchantID != row.OwnerID || !caller.Merchant.IsOwner() {
			return apperr.Forbidden("没有操作权限")
		}
		return nil
	case OwnerTypeCity:
		if caller.City == nil || !caller.HasCity(row.OwnerID) {
			return apperr.Forbidden("没有操作权限")
		}
		apiType := apiOwnerTypeFromDB(row.OwnerType, row.CredentialMetaJSON)
		role := caller.CityRole
		if role != APIOwnerCityAgent && role != APIOwnerCityOperator {
			role = APIOwnerCityOperator
		}
		if apiType != role {
			return apperr.Forbidden("没有操作权限")
		}
		return nil
	default:
		return apperr.Forbidden("没有操作权限")
	}
}

// AccountPatch 是渠道账号更新输入。
type AccountPatch struct {
	DisplayName        *string
	ExternalAccountID  *string
	AuthStatus         *string
	Status             *string
	AccessTokenRef     *string
	AccessTokenRefSet  bool
	RefreshTokenRef    *string
	RefreshTokenRefSet bool
	ExpiresAt          *time.Time
	ExpiresAtSet       bool
}

// UpdateAccount 更新账号显示名/状态/凭据引用。
func (s *Service) UpdateAccount(ctx context.Context, caller *Caller, actor Actor, id string, p AccountPatch) (*ChannelAccountRow, *apperr.E) {
	row, err := s.repo.GetChannelAccountByID(ctx, id)
	if err != nil {
		return nil, dbErr(err)
	}
	if row == nil {
		return nil, apperr.NotFound("渠道账号不存在")
	}
	if appErr := s.canManageAccount(caller, row); appErr != nil {
		return nil, appErr
	}
	before := map[string]any{
		"display_name": row.DisplayName, "external_account_id": row.ExternalID,
		"auth_status": row.AuthStatus, "status": row.Status,
	}
	now := s.now()
	if p.DisplayName != nil {
		v := strings.TrimSpace(*p.DisplayName)
		if v == "" || runeLen(v) > 128 {
			return nil, apperr.Validation("display_name 非法")
		}
		row.DisplayName = v
	}
	if p.ExternalAccountID != nil {
		v := strings.TrimSpace(*p.ExternalAccountID)
		if runeLen(v) > 128 {
			return nil, apperr.Validation("external_account_id 过长")
		}
		if v != row.ExternalID {
			dup, err := s.repo.GetChannelAccountByUnique(ctx, row.ChannelID, row.OwnerType, row.OwnerID, v)
			if err != nil {
				return nil, dbErr(err)
			}
			if dup != nil && dup.ID != row.ID {
				return nil, apperr.Conflict("相同归属与渠道侧账号的渠道账号已存在")
			}
			row.ExternalID = v
		}
	}
	meta := parseJSONMap(row.CredentialMetaJSON)
	if meta == nil {
		meta = map[string]any{}
	}
	if p.AccessTokenRefSet {
		ref := ""
		if p.AccessTokenRef != nil {
			ref = strings.TrimSpace(*p.AccessTokenRef)
		}
		if len(ref) > 255 {
			return nil, apperr.Validation("凭据引用过长")
		}
		if ref == "" {
			row.CredentialRef = nil
		} else {
			row.CredentialRef = &ref
			row.AuthStatus = AuthStatusAuthorized
			row.Status = AccountStatusActive
			if row.AuthorizedAt == nil {
				row.AuthorizedAt = timePtr(now)
			}
			row.RevokedAt = nil
		}
	}
	if p.RefreshTokenRefSet {
		ref := ""
		if p.RefreshTokenRef != nil {
			ref = strings.TrimSpace(*p.RefreshTokenRef)
		}
		if len(ref) > 255 {
			return nil, apperr.Validation("刷新令牌引用过长")
		}
		if ref == "" {
			delete(meta, "refresh_token_ref")
		} else {
			meta["refresh_token_ref"] = ref
		}
	}
	if p.ExpiresAtSet {
		if p.ExpiresAt != nil {
			if !p.ExpiresAt.After(now) {
				return nil, apperr.Validation("expires_at 必须晚于当前时间")
			}
			meta["expires_at"] = p.ExpiresAt.UTC().Format(time.RFC3339)
		} else {
			delete(meta, "expires_at")
		}
	}
	if p.AuthStatus != nil {
		v := strings.TrimSpace(*p.AuthStatus)
		if !validAuthStatus(v) {
			return nil, apperr.Validation("auth_status 非法")
		}
		row.AuthStatus = v
	}
	if p.Status != nil {
		v := strings.TrimSpace(*p.Status)
		if !validAccountStatus(v) {
			return nil, apperr.Validation("status 非法")
		}
		row.Status = v
	}
	// 状态一致性归一化。
	switch {
	case row.Status == AccountStatusRevoked || row.AuthStatus == AuthStatusRevoked:
		row.Status = AccountStatusRevoked
		row.AuthStatus = AuthStatusRevoked
		if row.RevokedAt == nil {
			row.RevokedAt = timePtr(now)
		}
	case row.Status == AccountStatusExpired || row.AuthStatus == AuthStatusExpired:
		row.Status = AccountStatusExpired
		row.AuthStatus = AuthStatusExpired
	case row.Status == AccountStatusActive:
		if row.AuthStatus == AuthStatusUnauthorized || row.AuthStatus == AuthStatusPending {
			row.AuthStatus = AuthStatusAuthorized
		}
		if row.AuthorizedAt == nil {
			row.AuthorizedAt = timePtr(now)
		}
		row.RevokedAt = nil
	case row.Status == AccountStatusPendingAuth && row.AuthStatus == AuthStatusAuthorized:
		row.Status = AccountStatusActive
	}
	row.CredentialMetaJSON = marshalJSON(meta)
	row.UpdatedAt = now
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		if err := s.repo.SaveChannelAccount(ctx, row); err != nil {
			return err
		}
		ev := actor.event(row.OwnerType, row.OwnerID, "channel_account.update", "channel_account", row.ID, before, map[string]any{
			"display_name": row.DisplayName, "external_account_id": row.ExternalID,
			"auth_status": row.AuthStatus, "status": row.Status,
		})
		return audit.Record(ctx, tx, ev)
	})
	if txErr != nil {
		return nil, dbErr(txErr)
	}
	return row, nil
}

func validAuthStatus(v string) bool {
	switch v {
	case AuthStatusUnauthorized, AuthStatusPending, AuthStatusAuthorized, AuthStatusExpired, AuthStatusRevoked:
		return true
	default:
		return false
	}
}

func validAccountStatus(v string) bool {
	switch v {
	case AccountStatusPendingAuth, AccountStatusActive, AccountStatusRevoked, AccountStatusExpired:
		return true
	default:
		return false
	}
}

// RevokeAccount 撤回渠道账号授权（幂等）。
func (s *Service) RevokeAccount(ctx context.Context, caller *Caller, actor Actor, id string) (*ChannelAccountRow, *apperr.E) {
	row, err := s.repo.GetChannelAccountByID(ctx, id)
	if err != nil {
		return nil, dbErr(err)
	}
	if row == nil {
		return nil, apperr.NotFound("渠道账号不存在")
	}
	if appErr := s.canManageAccount(caller, row); appErr != nil {
		return nil, appErr
	}
	if row.Status == AccountStatusRevoked && row.AuthStatus == AuthStatusRevoked {
		return row, nil
	}
	now := s.now()
	before := map[string]any{"auth_status": row.AuthStatus, "status": row.Status}
	row.Status = AccountStatusRevoked
	row.AuthStatus = AuthStatusRevoked
	row.RevokedAt = timePtr(now)
	row.UpdatedAt = now
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		if err := s.repo.SaveChannelAccount(ctx, row); err != nil {
			return err
		}
		ev := actor.event(row.OwnerType, row.OwnerID, "channel_account.revoke", "channel_account", row.ID, before, map[string]any{
			"auth_status": row.AuthStatus, "status": row.Status, "revoked_at": now,
		})
		return audit.Record(ctx, tx, ev)
	})
	if txErr != nil {
		return nil, dbErr(txErr)
	}
	return row, nil
}

// AccountAPIOwnerType 返回渠道账号对外暴露的 API owner_type。
func AccountAPIOwnerType(row *ChannelAccountRow) string {
	if row == nil {
		return ""
	}
	return apiOwnerTypeFromDB(row.OwnerType, row.CredentialMetaJSON)
}

// ShareSecret 返回分享令牌签名密钥（测试/装配需要）。
func (s *Service) ShareSecret() string { return s.shareSecret }

// PublicBaseURL 返回公开访问基址（测试/装配需要）。
func (s *Service) PublicBaseURL() string { return s.publicBase }

// SignShareToken 使用渠道域同一密钥签发分享类令牌（分发归因/分享卡共用）。
func (s *Service) SignShareToken(payload map[string]any) (string, error) {
	return storage.SignShareToken(s.shareSecret, payload)
}
