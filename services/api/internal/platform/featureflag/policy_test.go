package featureflag

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

type memoryStore struct {
	rows map[string][]FlagRow // key = feature_key
	err  error
}

func (m *memoryStore) LoadFlags(_ context.Context, _ Scope, key string) ([]FlagRow, error) {
	if m.err != nil {
		return nil, m.err
	}
	return m.rows[key], nil
}

func newTestResolver(rows ...FlagRow) *Resolver {
	byKey := map[string][]FlagRow{}
	for _, r := range rows {
		byKey[r.FeatureKey] = append(byKey[r.FeatureKey], r)
	}
	return NewResolverWithStore(&memoryStore{rows: byKey}, nil)
}

func TestRegistryCoversCanonicalKeys(t *testing.T) {
	if err := ValidateRegistry(); err != nil {
		t.Fatalf("ValidateRegistry: %v", err)
	}
	reg := Registry()
	keys := KnownKeys()
	if len(reg) != len(keys) || len(keys) != 17 {
		t.Fatalf("注册表条数 = %d, canonical keys = %d, want 17", len(reg), len(keys))
	}
	for i := range keys {
		if reg[i].Key != keys[i] {
			t.Errorf("Registry()[%d].Key = %q, want %q", i, reg[i].Key, keys[i])
		}
	}
	if _, ok := Lookup("trade.unknown"); ok {
		t.Error("Lookup 未知键应返回 false")
	}
	if DefaultValue("trade.unknown") {
		t.Error("未知键默认值应为 false")
	}
	// 首期生产 seed 口径：这些默认值与 seed 一致。
	wantDefaults := map[string]bool{
		CityAgentEnabled:          false,
		ChannelExternal:           false,
		CityOfficialAccountEnable: false,
		AgentRevenueEnabled:       false,
		PilotWhitelistOnly:        true,
		BillingSaaSFee:            true,
		BookingTrialNoPayment:     false,
	}
	for k, want := range wantDefaults {
		if got := DefaultValue(k); got != want {
			t.Errorf("DefaultValue(%s) = %v, want %v", k, got, want)
		}
	}
}

func TestResolverPriorityMerchantOverCityOverPlatform(t *testing.T) {
	ctx := context.Background()
	scope := Scope{CityID: "city1", MerchantID: "m1"}
	rows := []FlagRow{
		{ScopeType: "platform", ScopeID: "", FeatureKey: ContentPublish, Enabled: true, Version: 1},
		{ScopeType: "city", ScopeID: "city1", FeatureKey: ContentPublish, Enabled: false, Version: 2},
		{ScopeType: "merchant", ScopeID: "m1", FeatureKey: ContentPublish, Enabled: true, Version: 3},
	}
	r := newTestResolver(rows...)
	d := r.Resolve(ctx, scope, ContentPublish)
	if !d.Enabled || d.Source != "merchant" || d.Version != 3 {
		t.Fatalf("Resolve = %+v, want enabled from merchant v3", d)
	}

	// 无商户覆盖 → 城市关闭生效。
	r2 := newTestResolver(rows[0], rows[1])
	d2 := r2.Resolve(ctx, Scope{CityID: "city1"}, ContentPublish)
	if d2.Enabled || d2.Source != "city" || d2.Version != 2 {
		t.Fatalf("Resolve(city) = %+v, want disabled from city v2", d2)
	}

	// 无任何覆盖 → 默认值。
	r3 := newTestResolver()
	d3 := r3.Resolve(ctx, scope, ContentPublish)
	if !d3.Enabled || d3.Source != "default" {
		t.Fatalf("Resolve(default) = %+v, want enabled default", d3)
	}

	// 其它商户的覆盖行不参与判定（Store 已按 scope 过滤，这里验证 Store 返回的多余行被忽略）。
	r4 := newTestResolver(FlagRow{ScopeType: "merchant", ScopeID: "other", FeatureKey: ContentPublish, Enabled: false})
	if d4 := r4.Resolve(ctx, scope, ContentPublish); !d4.Enabled {
		t.Fatalf("Resolve(ignored other merchant) = %+v, want enabled", d4)
	}
}

func TestResolverKilledHighestPriority(t *testing.T) {
	ctx := context.Background()
	scope := Scope{CityID: "city1", MerchantID: "m1"}
	r := newTestResolver(
		FlagRow{ScopeType: "platform", ScopeID: "", FeatureKey: TradePayment, Enabled: true, Killed: true, Version: 5},
		FlagRow{ScopeType: "merchant", ScopeID: "m1", FeatureKey: TradePayment, Enabled: true, Version: 7},
	)
	d := r.Resolve(ctx, scope, TradePayment)
	if d.Enabled || !d.Killed {
		t.Fatalf("Resolve(killed) = %+v, want disabled+killed", d)
	}
	_, e := r.Check(ctx, scope, TradePayment)
	if e == nil || e.Code != "FEATURE_DISABLED" || e.HTTPStatus != 403 {
		t.Fatalf("Check(killed) = %+v, want 403 FEATURE_DISABLED", e)
	}
	if e.Details["feature_key"] != TradePayment {
		t.Errorf("details.feature_key = %v, want %s", e.Details["feature_key"], TradePayment)
	}
	if r.Enabled(ctx, scope, TradePayment) {
		t.Error("Enabled(killed) 应返回 false")
	}
}

func TestResolverConfigShallowMerge(t *testing.T) {
	ctx := context.Background()
	r := newTestResolver(
		FlagRow{ScopeType: "platform", ScopeID: "", FeatureKey: TradePayment, Enabled: true, ConfigJSON: []byte(`{"a":1,"b":"platform","nested":{"x":1}}`)},
		FlagRow{ScopeType: "city", ScopeID: "c1", FeatureKey: TradePayment, Enabled: true, ConfigJSON: []byte(`{"b":"city","c":true}`)},
		FlagRow{ScopeType: "merchant", ScopeID: "m1", FeatureKey: TradePayment, Enabled: true, ConfigJSON: []byte(`{"c":false,"d":4}`)},
	)
	d := r.Resolve(ctx, Scope{CityID: "c1", MerchantID: "m1"}, TradePayment)
	if !d.Enabled {
		t.Fatal("应启用")
	}
	if d.Config["a"] != float64(1) || d.Config["b"] != "city" || d.Config["c"] != false || d.Config["d"] != float64(4) {
		t.Fatalf("Config 浅合并结果 = %#v", d.Config)
	}
	if got := MergedConfig(d); strings.Join(got, ",") != "a,b,c,d,nested" {
		t.Errorf("MergedConfig = %v", got)
	}
}

func TestResolverOverridesDefaultsAndUnknown(t *testing.T) {
	ctx := context.Background()
	r := NewResolverWithStore(&memoryStore{rows: map[string][]FlagRow{}}, map[string]bool{
		CityAgentEnabled: true,
		"not.a.key":      true,
	})
	if d := r.Resolve(ctx, Scope{}, CityAgentEnabled); !d.Enabled || d.Source != "override" {
		t.Fatalf("override Resolve = %+v, want enabled+override", d)
	}
	if d := r.Resolve(ctx, Scope{}, ChannelExternal); d.Enabled || d.Source != "default" {
		t.Fatalf("default Resolve = %+v, want disabled+default", d)
	}
	if d := r.Resolve(ctx, Scope{}, "not.a.key"); d.Enabled || d.Source != "unknown" {
		t.Fatalf("unknown Resolve = %+v", d)
	}
	// 未知键 Check → FEATURE_DISABLED。
	if _, e := r.Check(ctx, Scope{}, "not.a.key"); e == nil || e.Code != "FEATURE_DISABLED" {
		t.Errorf("Check(unknown) = %+v", e)
	}
	// 数据库覆盖优先于环境 override。
	r2 := NewResolverWithStore(&memoryStore{rows: map[string][]FlagRow{
		CityAgentEnabled: {{ScopeType: "platform", ScopeID: "", FeatureKey: CityAgentEnabled, Enabled: false}},
	}}, map[string]bool{CityAgentEnabled: true})
	if d := r2.Resolve(ctx, Scope{}, CityAgentEnabled); d.Enabled || d.Source != "platform" {
		t.Fatalf("DB 覆盖应优先于 override: %+v", d)
	}
}

func TestResolverStoreErrorFallsBackToDefault(t *testing.T) {
	ctx := context.Background()
	r := NewResolverWithStore(&memoryStore{err: os.ErrDeadlineExceeded}, nil)
	if d := r.Resolve(ctx, Scope{}, TradePayment); !d.Enabled || d.Source != "default" {
		t.Fatalf("store 失败应降级默认值: %+v", d)
	}
	if d := r.Resolve(ctx, Scope{}, CityAgentEnabled); d.Enabled {
		t.Fatalf("store 失败降级默认 false: %+v", d)
	}
}

func TestNilResolverAndDBStoreNilSafe(t *testing.T) {
	ctx := context.Background()
	var r *Resolver
	if d := r.Resolve(ctx, Scope{}, TradePayment); !d.Enabled || d.Source != "default" {
		t.Errorf("nil resolver Resolve = %+v, want default/disabled", d)
	}
	// DBStore(nil) 返回空。
	s := NewDBStore(nil)
	rows, err := s.LoadFlags(ctx, Scope{}, TradePayment)
	if err != nil || len(rows) != 0 {
		t.Errorf("DBStore(nil).LoadFlags = %v, %v", rows, err)
	}
	// NewResolver(nil, nil) 仅默认值。
	r2 := NewResolver(nil, nil)
	if !r2.Enabled(ctx, Scope{}, TradePayment) {
		t.Error("NewResolver(nil) 应返回注册表默认值")
	}
	var nilStore *DBStore
	if rows, err := nilStore.LoadFlags(ctx, Scope{}, TradePayment); err != nil || len(rows) != 0 {
		t.Errorf("nil *DBStore.LoadFlags = %v, %v", rows, err)
	}
}

func TestPolicyCoversAllOpenAPIOperations(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "openapi", "openapi.yaml"))
	if err != nil {
		t.Fatalf("读取 openapi.yaml 失败: %v", err)
	}
	// 提取所有 path + method（OpenAPI 3 级别缩进：两空格路径、四空格方法）。
	rePath := regexp.MustCompile(`^  (/[^:]+):\s*$`)
	reMethod := regexp.MustCompile(`^    (get|post|put|patch|delete):\s*$`)
	var ops []string
	var cur string
	for _, line := range strings.Split(string(raw), "\n") {
		if m := rePath.FindStringSubmatch(line); m != nil {
			cur = m[1]
			continue
		}
		if m := reMethod.FindStringSubmatch(line); m != nil && cur != "" {
			p := cur
			seg := strings.Split(p, "/")
			for i, s := range seg {
				if strings.HasPrefix(s, "{") && strings.HasSuffix(s, "}") {
					seg[i] = ":" + strings.TrimSuffix(strings.TrimPrefix(s, "{"), "}")
				}
			}
			ops = append(ops, strings.ToUpper(m[1])+" "+strings.Join(seg, "/"))
		}
	}
	if len(ops) != 208 {
		t.Fatalf("OpenAPI 操作数 = %d, want 208", len(ops))
	}
	sort.Strings(ops)
	for _, op := range ops {
		method, path := op[:strings.Index(op, " ")], op[strings.Index(op, " ")+1:]
		if _, ok := PolicyFor(method, path); !ok {
			t.Errorf("缺少路由策略: %s", op)
		}
	}
	if len(routePolicies) != len(ops) {
		t.Errorf("策略表条数 = %d, want %d", len(routePolicies), len(ops))
	}
}

func TestPolicyKeyActionSemantics(t *testing.T) {
	cases := []struct {
		method, path string
		key          string
		bypass       bool
		extra        []string
	}{
		{"GET", "/v1/merchant/sessions", TradeBooking, true, nil},
		{"POST", "/v1/merchant/sessions", TradeBooking, false, nil},
		{"POST", "/v1/merchant/sessions/:id/publish", TradeBooking, false, nil},
		{"POST", "/v1/bookings", TradePayment, false, []string{TradeBooking}},
		{"GET", "/v1/bookings/:id", TradePayment, true, nil},
		{"POST", "/v1/bookings/:id/redeem", TradePayment, true, nil},
		{"POST", "/v1/bookings/:id/cancel", TradePayment, true, nil},
		{"POST", "/v1/bookings/:id/refund", TradePayment, true, nil},
		{"GET", "/v1/merchant/redemptions/lookup", TradePayment, true, nil},
		{"POST", "/v1/merchant/redemptions", TradePayment, true, nil},
		{"POST", "/v1/distribution-tasks", ContentPublish, false, nil},
		{"POST", "/v1/distribution-tasks/:id/submit", ContentPublish, false, nil},
		{"GET", "/v1/distribution-tasks/:id", ContentPublish, true, nil},
		{"POST", "/v1/distribution-tasks/:id/withdraw", ContentPublish, true, nil},
		{"POST", "/v1/distribution-tasks/:id/manual-publish", ContentPublish, true, nil},
		{"GET", "/v1/agent/dashboard", CityAgentEnabled, false, nil},
		{"GET", "/v1/agent/channel-accounts", CityAgentEnabled, false, []string{CityOfficialAccountEnable}},
		{"POST", "/v1/agent/channel-accounts", CityAgentEnabled, false, []string{CityOfficialAccountEnable}},
		{"GET", "/v1/agent/revenue", CityAgentEnabled, false, []string{AgentRevenueEnabled}},
		{"POST", "/v1/agent/revenue/settlement-requests", CityAgentEnabled, false, []string{AgentRevenueEnabled}},
		{"POST", "/v1/agent/distribution-tasks", CityAgentEnabled, false, []string{ContentPublish}},
		{"POST", "/v1/channel-accounts", ChannelExternal, false, nil},
		{"GET", "/v1/content-pool", ContentCreation, true, nil},
		{"GET", "/v1/ai/status", "", false, nil},
	}
	for _, tc := range cases {
		p, ok := PolicyFor(tc.method, tc.path)
		if !ok {
			t.Errorf("%s %s 未配置策略", tc.method, tc.path)
			continue
		}
		if p.Key != tc.key || p.BypassOnDisable != tc.bypass {
			t.Errorf("%s %s: key=%q bypass=%v, want key=%q bypass=%v", tc.method, tc.path, p.Key, p.BypassOnDisable, tc.key, tc.bypass)
		}
		if strings.Join(p.ExtraKeys, ",") != strings.Join(tc.extra, ",") {
			t.Errorf("%s %s: extra=%v, want %v", tc.method, tc.path, p.ExtraKeys, tc.extra)
		}
	}
	p, _ := PolicyFor("POST", "/v1/bookings")
	if !p.TrialNoPaymentException {
		t.Error("POST /v1/bookings 应支持无款试预约例外")
	}
}

func TestPolicyEvaluateBypassOnDisable(t *testing.T) {
	ctx := context.Background()
	// trade.payment=false，其余默认。
	off := newTestResolver(FlagRow{ScopeType: "platform", ScopeID: "", FeatureKey: TradePayment, Enabled: false, Version: 1})
	scope := Scope{CityID: "c1", MerchantID: "m1"}

	// 新下单拒绝。
	p, _ := PolicyFor("POST", "/v1/bookings")
	ev := p.Evaluate(ctx, off, scope, "")
	if ev.Allowed || ev.DeniedKey != TradePayment {
		t.Fatalf("POST /v1/bookings: %+v, want denied by trade.payment", ev)
	}
	// 即使 trial_no_payment 未开，仍拒绝。
	// 已有订单的查询/取消/退款/核销放行。
	for _, op := range [][2]string{
		{"GET", "/v1/bookings/:id"},
		{"POST", "/v1/bookings/:id/cancel"},
		{"POST", "/v1/bookings/:id/refund"},
		{"POST", "/v1/bookings/:id/redeem"},
		{"GET", "/v1/merchant/orders"},
		{"POST", "/v1/merchant/redemptions"},
	} {
		pp, _ := PolicyFor(op[0], op[1])
		ev := pp.Evaluate(ctx, off, scope, "")
		if !ev.Allowed || !ev.Bypassed {
			t.Errorf("%s %s: %+v, want allowed+bypassed", op[0], op[1], ev)
		}
	}

	// content.publish=false：新建/提交拒绝；查询/撤回/人工回填放行。
	offPub := newTestResolver(FlagRow{ScopeType: "platform", ScopeID: "", FeatureKey: ContentPublish, Enabled: false})
	for _, op := range [][2]string{
		{"POST", "/v1/distribution-tasks"},
		{"POST", "/v1/distribution-tasks/:id/submit"},
	} {
		pp, _ := PolicyFor(op[0], op[1])
		if ev := pp.Evaluate(ctx, offPub, scope, ""); ev.Allowed || ev.DeniedKey != ContentPublish {
			t.Errorf("%s %s: %+v, want denied by content.publish", op[0], op[1], ev)
		}
	}
	for _, op := range [][2]string{
		{"GET", "/v1/distribution-tasks/:id"},
		{"POST", "/v1/distribution-tasks/:id/withdraw"},
		{"POST", "/v1/distribution-tasks/:id/manual-publish"},
	} {
		pp, _ := PolicyFor(op[0], op[1])
		if ev := pp.Evaluate(ctx, offPub, scope, ""); !ev.Allowed || !ev.Bypassed {
			t.Errorf("%s %s: %+v, want allowed+bypassed", op[0], op[1], ev)
		}
	}
}

func TestPolicyEvaluateTrialNoPayment(t *testing.T) {
	ctx := context.Background()
	p, _ := PolicyFor("POST", "/v1/bookings")
	scope := Scope{CityID: "c1", MerchantID: "m1"}

	// trade.payment=false + booking.trial_no_payment=true → 允许无款试预约。
	r := newTestResolver(
		FlagRow{ScopeType: "platform", ScopeID: "", FeatureKey: TradePayment, Enabled: false},
		FlagRow{ScopeType: "platform", ScopeID: "", FeatureKey: BookingTrialNoPayment, Enabled: true},
	)
	ev := p.Evaluate(ctx, r, scope, "")
	if !ev.Allowed || !ev.TrialNoPayment {
		t.Fatalf("trial 例外应放行: %+v", ev)
	}

	// trade.payment=false + trial=true 但 trade.booking=false → 拒绝。
	r2 := newTestResolver(
		FlagRow{ScopeType: "platform", ScopeID: "", FeatureKey: TradePayment, Enabled: false},
		FlagRow{ScopeType: "platform", ScopeID: "", FeatureKey: BookingTrialNoPayment, Enabled: true},
		FlagRow{ScopeType: "platform", ScopeID: "", FeatureKey: TradeBooking, Enabled: false},
	)
	if ev := p.Evaluate(ctx, r2, scope, ""); ev.Allowed || ev.DeniedKey != TradeBooking {
		t.Fatalf("trade.booking 关闭应拒绝: %+v", ev)
	}

	// trade.payment=true + booking.trial_no_payment=true → 正常支付下单。
	r3 := newTestResolver(
		FlagRow{ScopeType: "platform", ScopeID: "", FeatureKey: TradePayment, Enabled: true},
		FlagRow{ScopeType: "platform", ScopeID: "", FeatureKey: BookingTrialNoPayment, Enabled: true},
	)
	ev = p.Evaluate(ctx, r3, scope, "")
	if !ev.Allowed || ev.TrialNoPayment {
		t.Fatalf("payment=true 时应正常放行: %+v", ev)
	}
}

func TestPolicyEvaluateAIAdviceDynamic(t *testing.T) {
	ctx := context.Background()
	p, _ := PolicyFor("POST", "/v1/ai/advice")
	if p.Dynamic != DynamicAIAdvice {
		t.Fatalf("POST /v1/ai/advice Dynamic = %q", p.Dynamic)
	}
	r := newTestResolver(
		FlagRow{ScopeType: "platform", ScopeID: "", FeatureKey: AIMaterial, Enabled: false},
		FlagRow{ScopeType: "platform", ScopeID: "", FeatureKey: AIBusiness, Enabled: true},
		FlagRow{ScopeType: "platform", ScopeID: "", FeatureKey: AICity, Enabled: false, Killed: true},
	)
	if ev := p.Evaluate(ctx, r, Scope{}, AIAdviceKey("material")); ev.Allowed || ev.DeniedKey != AIMaterial {
		t.Errorf("material 关闭应拒绝: %+v", ev)
	}
	if ev := p.Evaluate(ctx, r, Scope{}, AIAdviceKey("business")); !ev.Allowed {
		t.Errorf("business 开启应放行: %+v", ev)
	}
	ev := p.Evaluate(ctx, r, Scope{}, AIAdviceKey("city"))
	if ev.Allowed || ev.DeniedKey != AICity || !ev.Killed {
		t.Errorf("city killed 应拒绝: %+v", ev)
	}
	if ev := p.Evaluate(ctx, r, Scope{}, AIAdviceKey("bogus")); !ev.Allowed {
		t.Errorf("非法 assistant_type 应交由 handler 返回 400: %+v", ev)
	}
	if AIAdviceKey("MATERIAL") != AIMaterial {
		t.Error("assistant_type 应大小写不敏感")
	}

	// GET /v1/ai/advice 为 AnyOf(ai.*)。
	gp, _ := PolicyFor("GET", "/v1/ai/advice")
	if ev := gp.Evaluate(ctx, r, Scope{}, ""); !ev.Allowed {
		t.Errorf("任一 AI 开关开启应放行: %+v", ev)
	}
	allOff := newTestResolver(
		FlagRow{ScopeType: "platform", ScopeID: "", FeatureKey: AIMaterial, Enabled: false},
		FlagRow{ScopeType: "platform", ScopeID: "", FeatureKey: AIBusiness, Enabled: false},
		FlagRow{ScopeType: "platform", ScopeID: "", FeatureKey: AICity, Enabled: false},
	)
	if ev := gp.Evaluate(ctx, allOff, Scope{}, ""); ev.Allowed || ev.DeniedKey == "" {
		t.Errorf("全部 AI 开关关闭应拒绝: %+v", ev)
	}
}

func TestPolicyEvaluateLoginProviderChannelExternal(t *testing.T) {
	ctx := context.Background()
	p, _ := PolicyFor("POST", "/v1/auth/login")
	if p.Dynamic != DynamicLoginProvider {
		t.Fatalf("POST /v1/auth/login Dynamic = %q", p.Dynamic)
	}
	off := newTestResolver(FlagRow{ScopeType: "platform", ScopeID: "", FeatureKey: ChannelExternal, Enabled: false})
	// 内置 provider 放行。
	for _, prov := range []string{"password", "wechat_miniapp", "mock", ""} {
		if ev := p.Evaluate(ctx, off, Scope{}, ExternalLoginKey(prov)); !ev.Allowed {
			t.Errorf("内置 provider %q 应放行: %+v", prov, ev)
		}
	}
	// 外部 provider（抖音）拒绝。
	ev := p.Evaluate(ctx, off, Scope{}, ExternalLoginKey("douyin"))
	if ev.Allowed || ev.DeniedKey != ChannelExternal {
		t.Fatalf("外部 provider 应被 channel.external 拒绝: %+v", ev)
	}
	if _, e := off.Check(ctx, Scope{}, ev.DeniedKey); e == nil || e.Code != "FEATURE_DISABLED" {
		t.Errorf("Check(channel.external) = %+v", e)
	}
	// 开启后放行。
	on := newTestResolver(FlagRow{ScopeType: "platform", ScopeID: "", FeatureKey: ChannelExternal, Enabled: true})
	if ev := p.Evaluate(ctx, on, Scope{}, ExternalLoginKey("douyin")); !ev.Allowed {
		t.Errorf("channel.external=true 应放行: %+v", ev)
	}
}

func TestPolicyEvaluateAgentRouteExtraKeys(t *testing.T) {
	ctx := context.Background()
	// city_agent.enabled=true，但 city_official_account.enabled=false、agent_revenue.enabled=false、content.publish=false。
	r := newTestResolver(
		FlagRow{ScopeType: "platform", ScopeID: "", FeatureKey: CityAgentEnabled, Enabled: true},
		FlagRow{ScopeType: "platform", ScopeID: "", FeatureKey: CityOfficialAccountEnable, Enabled: false},
		FlagRow{ScopeType: "platform", ScopeID: "", FeatureKey: AgentRevenueEnabled, Enabled: false},
		FlagRow{ScopeType: "platform", ScopeID: "", FeatureKey: ContentPublish, Enabled: false},
		rpRow(ContentPublish, false),
	)
	for _, tc := range []struct{ method, path, wantKey string }{
		{"GET", "/v1/agent/channel-accounts", CityOfficialAccountEnable},
		{"POST", "/v1/agent/channel-accounts", CityOfficialAccountEnable},
		{"GET", "/v1/agent/revenue", AgentRevenueEnabled},
		{"POST", "/v1/agent/revenue/settlement-requests", AgentRevenueEnabled},
		{"POST", "/v1/agent/distribution-tasks", ContentPublish},
	} {
		p, _ := PolicyFor(tc.method, tc.path)
		ev := p.Evaluate(ctx, r, Scope{}, "")
		if ev.Allowed || ev.DeniedKey != tc.wantKey {
			t.Errorf("%s %s: %+v, want denied by %s", tc.method, tc.path, ev, tc.wantKey)
		}
	}
	// 普通代理路由仅受 city_agent.enabled。
	p, _ := PolicyFor("GET", "/v1/agent/dashboard")
	if ev := p.Evaluate(ctx, r, Scope{}, ""); !ev.Allowed {
		t.Errorf("city_agent=true 时 dashboard 应放行: %+v", ev)
	}
	// city_agent.enabled=false → 全部拒绝。
	off := newTestResolver(FlagRow{ScopeType: "platform", ScopeID: "", FeatureKey: CityAgentEnabled, Enabled: false})
	if ev := p.Evaluate(ctx, off, Scope{}, ""); ev.Allowed || ev.DeniedKey != CityAgentEnabled {
		t.Errorf("city_agent=false 应拒绝: %+v", ev)
	}
}

func rpRow(key string, enabled bool) FlagRow {
	return FlagRow{ScopeType: "platform", ScopeID: "", FeatureKey: key, Enabled: enabled}
}

func TestPolicyDefaultAndUnknownRoute(t *testing.T) {
	if p, ok := PolicyFor("GET", "/v1/not-configured"); ok || p.Key != "" || p.Action != ActionRead {
		t.Errorf("未配置路由 PolicyFor = %+v, %v", p, ok)
	}
	if p, ok := PolicyFor("POST", "/v1/not-configured"); ok || p.Action != ActionWrite {
		t.Errorf("未配置 POST 路由 PolicyFor = %+v, %v", p, ok)
	}
	// 未配置路由恒放行。
	r := newTestResolver(FlagRow{ScopeType: "platform", ScopeID: "", FeatureKey: CityAgentEnabled, Enabled: false})
	if ev := (RoutePolicy{Method: "POST", Path: "/x"}).Evaluate(context.Background(), r, Scope{}, ""); !ev.Allowed {
		t.Errorf("无限制路由应放行: %+v", ev)
	}
	// Policies 返回副本。
	ps := Policies()
	ps[0].Key = "tampered"
	if p2, _ := PolicyFor(ps[0].Method, ps[0].Path); p2.Key == "tampered" {
		t.Error("Policies() 应返回副本")
	}
}
