package featureflag

import (
	"context"
	"encoding/json"
	"sort"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
)

// Scope 是开关解析的作用域（平台级总是参与；城市/商户为空表示该层级无覆盖）。
// 归属字段只来自已认证会话、路径参数或资源查询结果，绝不取自请求体。
type Scope struct {
	CityID     string
	MerchantID string
}

// Decision 是一次开关解析的结果（enabled + 合并后的 config_json + 生效来源）。
type Decision struct {
	Key     string
	Enabled bool
	Killed  bool
	Config  map[string]any
	Version int
	Source  string // platform / city / merchant / default / override / unknown
}

// FlagRow 是 feature_flag 表的只读投影（用于单条 SQL 读取三级作用域快照）。
type FlagRow struct {
	ScopeType  string
	ScopeID    string
	FeatureKey string
	Enabled    bool
	Killed     bool
	ConfigJSON []byte
	Version    int
}

// Store 提供开关覆盖行的读取（DB 实现见 DBStore；单测可注入内存实现）。
type Store interface {
	LoadFlags(ctx context.Context, scope Scope, key string) ([]FlagRow, error)
}

// DBStore 基于 GORM 读取 feature_flag（一次 SELECT 读取平台/城市/商户三行，保证快照一致）。
type DBStore struct {
	gdb *gorm.DB
}

// NewDBStore 构造数据库开关存储。
func NewDBStore(gdb *gorm.DB) *DBStore { return &DBStore{gdb: gdb} }

// LoadFlags 单条 SQL 读取 platform/city/merchant 三个作用域对指定 key 的覆盖行。
// 单条 SELECT 在 MySQL 一致性读下得到同一快照，并发切换开关不会读到中间态组合。
func (s *DBStore) LoadFlags(ctx context.Context, scope Scope, key string) ([]FlagRow, error) {
	if s == nil || s.gdb == nil {
		return nil, nil
	}
	conn := db.Conn(ctx, s.gdb)
	if conn == nil {
		return nil, nil
	}
	const stmt = "SELECT `scope_type`, `scope_id`, `feature_key`, `enabled`, `killed`, `config_json`, `config_version` " +
		"FROM `feature_flag` WHERE `feature_key` = ? AND (" +
		"(`scope_type` = 'platform' AND `scope_id` = '')" +
		" OR (`scope_type` = 'city' AND `scope_id` = ? AND ? <> '')" +
		" OR (`scope_type` = 'merchant' AND `scope_id` = ? AND ? <> ''))"
	rows, err := conn.Raw(stmt, key, scope.CityID, scope.CityID, scope.MerchantID, scope.MerchantID).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FlagRow
	for rows.Next() {
		var r FlagRow
		if err := rows.Scan(&r.ScopeType, &r.ScopeID, &r.FeatureKey, &r.Enabled, &r.Killed, &r.ConfigJSON, &r.Version); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// Resolver 解析功能开关：平台 → 城市 → 商户逐级覆盖，killed=true 最高优先。
type Resolver struct {
	store     Store
	overrides map[string]bool
}

// NewResolver 构造解析器；gdb 为 nil 时仅使用注册表默认值与环境覆盖（nil-safe）。
func NewResolver(gdb *gorm.DB, overrides map[string]bool) *Resolver {
	r := &Resolver{overrides: copyOverrides(overrides)}
	if gdb != nil {
		r.store = NewDBStore(gdb)
	}
	return r
}

// NewResolverWithStore 使用自定义 Store 构造解析器（单测用）。
func NewResolverWithStore(store Store, overrides map[string]bool) *Resolver {
	return &Resolver{store: store, overrides: copyOverrides(overrides)}
}

func copyOverrides(in map[string]bool) map[string]bool {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]bool, len(in))
	for k, v := range in {
		if IsKnown(k) {
			out[k] = v
		}
	}
	return out
}

// Resolve 解析指定作用域下 key 的生效值。
//
// 规则（架构 §3.2）：
//   - 依次取商户 → 城市 → 平台；enabled 取最细粒度的覆盖值；
//   - config_json 按平台 → 城市 → 商户浅合并（越细粒度同名键覆盖上层）；
//   - 任一行 killed=true 时强制关闭（平台级紧急关闭优先于一切），Killed 为 true；
//   - 数据库无任何覆盖行时：环境变量 FeatureOverrides 优先，其次注册表默认值；
//   - 未知 key 恒为关闭。
func (r *Resolver) Resolve(ctx context.Context, scope Scope, key string) Decision {
	if !IsKnown(key) {
		return Decision{Key: key, Enabled: false, Config: map[string]any{}, Source: "unknown"}
	}
	var rows []FlagRow
	if r != nil && r.store != nil {
		loaded, err := r.store.LoadFlags(ctx, scope, key)
		if err == nil {
			rows = loaded
		}
		// 读取失败时降级为默认值（并保持 killed=false），避免因缓存/存储抖动误放行或误拦截全部请求。
	}
	return r.decide(key, scope, rows)
}

func (r *Resolver) decide(key string, scope Scope, rows []FlagRow) Decision {
	byScope := make(map[string]FlagRow, 3)
	for _, row := range rows {
		if row.FeatureKey != key {
			continue
		}
		switch row.ScopeType {
		case "platform":
			if row.ScopeID == "" {
				byScope["platform"] = row
			}
		case "city":
			if row.ScopeID != "" && row.ScopeID == scope.CityID {
				byScope["city"] = row
			}
		case "merchant":
			if row.ScopeID != "" && row.ScopeID == scope.MerchantID {
				byScope["merchant"] = row
			}
		}
	}
	d := Decision{Key: key, Config: map[string]any{}}
	if len(byScope) == 0 {
		enabled := DefaultValue(key)
		d.Source = "default"
		if r != nil {
			if v, ok := r.overrides[key]; ok {
				enabled = v
				d.Source = "override"
			}
		}
		d.Enabled = enabled
		return d
	}
	mergeRowConfig(d.Config, byScope["platform"])
	mergeRowConfig(d.Config, byScope["city"])
	mergeRowConfig(d.Config, byScope["merchant"])
	// killed=true 最高优先（任一作用域，尤其平台级紧急关闭）。
	for _, st := range []string{"platform", "city", "merchant"} {
		if row, ok := byScope[st]; ok && row.Killed {
			d.Killed = true
			d.Enabled = false
		}
	}
	// enabled 取最细粒度存在的覆盖行。
	for _, st := range []string{"merchant", "city", "platform"} {
		if row, ok := byScope[st]; ok {
			d.Enabled = row.Enabled && !d.Killed
			d.Version = row.Version
			d.Source = st
			break
		}
	}
	if d.Killed {
		d.Enabled = false
	}
	return d
}

func mergeRowConfig(dst map[string]any, row FlagRow) {
	if len(row.ConfigJSON) == 0 {
		return
	}
	var m map[string]any
	if err := json.Unmarshal(row.ConfigJSON, &m); err != nil || m == nil {
		return
	}
	for k, v := range m {
		dst[k] = v
	}
}

// Check 解析并校验开关；关闭（或 killed）时返回 403 FEATURE_DISABLED（details.feature_key=key）。
func (r *Resolver) Check(ctx context.Context, scope Scope, key string) (Decision, *apperr.E) {
	d := r.Resolve(ctx, scope, key)
	if d.Enabled && !d.Killed {
		return d, nil
	}
	return d, apperr.FeatureDisabled(key, "")
}

// Enabled 是 Check 的布尔便捷形式。
func (r *Resolver) Enabled(ctx context.Context, scope Scope, key string) bool {
	d := r.Resolve(ctx, scope, key)
	return d.Enabled && !d.Killed
}

// MergedConfig 返回合并后的 config_json 键列表（按字典序，便于测试与文档输出）。
func MergedConfig(d Decision) []string {
	if len(d.Config) == 0 {
		return nil
	}
	keys := make([]string, 0, len(d.Config))
	for k := range d.Config {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
