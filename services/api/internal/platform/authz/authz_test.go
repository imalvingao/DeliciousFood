package authz

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
)

type memStore struct {
	grants    map[string][]GrantRow
	agentCity map[string]bool // key userID + "|" + cityID
	listErr   error
	agentErr  error
	calls     int
}

func (m *memStore) ListActiveGrants(_ context.Context, userID string) ([]GrantRow, error) {
	m.calls++
	if m.listErr != nil {
		return nil, m.listErr
	}
	return append([]GrantRow(nil), m.grants[userID]...), nil
}

func (m *memStore) HasActiveAgentCity(_ context.Context, userID, cityID string, _ time.Time) (bool, error) {
	if m.agentErr != nil {
		return false, m.agentErr
	}
	return m.agentCity[userID+"|"+cityID], nil
}

func grant(userID, role, scopeType, scopeID string, perms string) GrantRow {
	g := GrantRow{ID: userID + "-" + role + "-" + scopeID, UserID: userID, Role: role, ScopeType: scopeType, ScopeID: scopeID}
	if perms != "" {
		g.PermissionsJSON = []byte(perms)
	}
	return g
}

func TestRequirePermissionMatrix(t *testing.T) {
	store := &memStore{
		grants: map[string][]GrantRow{
			"admin": {
				grant("admin", RolePlatformAdmin, ScopePlatform, "", ""),
			},
			"admin-billing": {
				grant("admin-billing", RolePlatformAdmin, ScopePlatform, "", `["billing.manage"]`),
			},
			"operator-c1": {
				grant("operator-c1", RoleCityOperator, ScopeCity, "c1", ""),
			},
			"agent-c1": {
				grant("agent-c1", RoleCityAgent, ScopeCity, "c1", ""),
			},
			"agent-inactive": {
				grant("agent-inactive", RoleCityAgent, ScopeCity, "c2", ""),
			},
			"owner-m1": {
				grant("owner-m1", RoleMerchantOwner, ScopeMerchant, "m1", `["session.edit","trade.redeem","content.publish"]`),
			},
			"staff-redeem": {
				grant("staff-redeem", RoleMerchantStaff, ScopeMerchant, "m1", `["trade.redeem"]`),
			},
			"staff-default": {
				grant("staff-default", RoleMerchantStaff, ScopeMerchant, "m1", ""),
			},
			"staff-session": {
				grant("staff-session", RoleMerchantStaff, ScopeMerchant, "m1", `["session.edit"]`),
			},
		},
		agentCity: map[string]bool{"agent-c1|c1": true},
	}
	a := NewAuthorizer(store)

	cases := []struct {
		name    string
		userID  string
		check   Check
		allowed bool
		reason  string
	}{
		// ---- platform_admin ----
		{"admin flag manage", "admin", Check{Roles: []string{RolePlatformAdmin}, Permission: PermFlagManage}, true, ""},
		{"admin billing any city", "admin", Check{Roles: []string{RolePlatformAdmin}, Permission: PermBillingManage, Scope: Scope{CityID: "c9", MerchantID: "m9"}}, true, ""},
		{"admin limited allows listed", "admin-billing", Check{Roles: []string{RolePlatformAdmin}, Permission: PermBillingManage}, true, ""},
		{"admin limited denies unlisted", "admin-billing", Check{Roles: []string{RolePlatformAdmin}, Permission: PermFlagManage}, false, DenyPermission},
		// ---- city_operator ----
		{"operator same city", "operator-c1", Check{Roles: []string{RoleCityOperator}, Permission: PermSessionEdit, Scope: Scope{CityID: "c1"}}, true, ""},
		{"operator other city denied", "operator-c1", Check{Roles: []string{RoleCityOperator}, Scope: Scope{CityID: "c2"}}, false, DenyScope},
		{"operator merchant without city denied", "operator-c1", Check{Roles: []string{RoleCityOperator}, Scope: Scope{MerchantID: "m1"}}, false, DenyScope},
		// ---- city_agent ----
		{"agent same city active", "agent-c1", Check{Roles: []string{RoleCityAgent}, RequireAgentCity: true, Scope: Scope{CityID: "c1"}}, true, ""},
		{"agent inactive agent_city denied", "agent-c1", Check{Roles: []string{RoleCityAgent}, RequireAgentCity: true, Scope: Scope{CityID: "c2"}}, false, DenyScope},
		{"agent require city checks grant city when scope empty", "agent-c1", Check{Roles: []string{RoleCityAgent}, RequireAgentCity: true, Scope: Scope{}}, true, ""},
		{"agent other city denied", "agent-inactive", Check{Roles: []string{RoleCityAgent}, RequireAgentCity: true, Scope: Scope{CityID: "c3"}}, false, DenyScope},
		{"agent same city but agent_city inactive", "agent-inactive", Check{Roles: []string{RoleCityAgent}, RequireAgentCity: true, Scope: Scope{CityID: "c2"}}, false, DenyAgentCity},
		{"operator cannot call city_agent route", "operator-c1", Check{Roles: []string{RoleCityAgent}, RequireAgentCity: true, Scope: Scope{CityID: "c1"}}, false, DenyNoGrant},
		{"platform admin may stand in for agent", "admin", Check{Roles: []string{RoleCityAgent}, AllowPlatformAdmin: true, Scope: Scope{CityID: "c1"}}, true, ""},
		{"merchant owner cannot access agent route", "owner-m1", Check{Roles: []string{RoleCityAgent}, AllowPlatformAdmin: true, Scope: Scope{CityID: "c1"}}, false, DenyNoGrant},
		// ---- merchant_owner ----
		{"owner own merchant", "owner-m1", Check{Roles: []string{RoleMerchantOwner}, Permission: PermSessionEdit, Scope: Scope{MerchantID: "m1"}}, true, ""},
		{"owner other merchant denied", "owner-m1", Check{Roles: []string{RoleMerchantOwner}, Scope: Scope{MerchantID: "m2"}}, false, DenyScope},
		{"owner cannot access admin", "owner-m1", Check{Roles: []string{RolePlatformAdmin}, Scope: Scope{}}, false, DenyNoGrant},
		// ---- merchant_staff ----
		{"staff redeem allowed", "staff-redeem", Check{Roles: []string{RoleMerchantOwner, RoleMerchantStaff}, Permission: PermTradeRedeem, Scope: Scope{MerchantID: "m1"}}, true, ""},
		{"staff session edit denied", "staff-redeem", Check{Roles: []string{RoleMerchantOwner, RoleMerchantStaff}, Permission: PermSessionEdit, Scope: Scope{MerchantID: "m1"}}, false, DenyPermission},
		{"staff default redeem allowed", "staff-default", Check{Roles: []string{RoleMerchantOwner, RoleMerchantStaff}, Permission: PermTradeRedeem, Scope: Scope{MerchantID: "m1"}}, true, ""},
		{"staff default session edit denied", "staff-default", Check{Roles: []string{RoleMerchantOwner, RoleMerchantStaff}, Permission: PermSessionEdit, Scope: Scope{MerchantID: "m1"}}, false, DenyPermission},
		{"staff with session edit allowed", "staff-session", Check{Roles: []string{RoleMerchantOwner, RoleMerchantStaff}, Permission: PermSessionEdit, Scope: Scope{MerchantID: "m1"}}, true, ""},
		{"staff redeem denied when only session", "staff-session", Check{Roles: []string{RoleMerchantOwner, RoleMerchantStaff}, Permission: PermTradeRedeem, Scope: Scope{MerchantID: "m1"}}, false, DenyPermission},
		{"staff other merchant denied", "staff-redeem", Check{Roles: []string{RoleMerchantOwner, RoleMerchantStaff}, Permission: PermTradeRedeem, Scope: Scope{MerchantID: "m2"}}, false, DenyScope},
		{"staff cannot access admin", "staff-redeem", Check{Roles: []string{RolePlatformAdmin}, Scope: Scope{}}, false, DenyNoGrant},
		// ---- customer / arbitrary authenticated ----
		{"customer any authenticated", "cust-1", Check{Scope: Scope{}}, true, ""},
		{"unknown user with roles denied", "ghost", Check{Roles: []string{RoleMerchantOwner}, Scope: Scope{MerchantID: "m1"}}, false, DenyNoGrant},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dec, err := a.Require(context.Background(), tc.userID, tc.check)
			if tc.allowed {
				if err != nil {
					t.Fatalf("Require err = %v, want allowed", err)
				}
				if dec == nil || !dec.Allowed {
					t.Fatalf("decision = %#v, want allowed", dec)
				}
				return
			}
			if err == nil {
				t.Fatalf("Require allowed, want denied (%s)", tc.reason)
			}
			if err.Code != apperr.CodeForbidden || err.HTTPStatus != 403 {
				t.Fatalf("err = %v, want 403 FORBIDDEN", err)
			}
			if dec == nil || dec.Allowed {
				t.Fatalf("decision = %#v, want denied", dec)
			}
			if tc.reason != "" && dec.Reason != tc.reason {
				t.Errorf("reason = %q, want %q", dec.Reason, tc.reason)
			}
		})
	}
}

func TestRequireRevocationImmediate(t *testing.T) {
	store := &memStore{grants: map[string][]GrantRow{
		"u1": {grant("u1", RoleCityAgent, ScopeCity, "c1", "")},
	}, agentCity: map[string]bool{"u1|c1": true}}
	a := NewAuthorizer(store)
	if _, err := a.Require(context.Background(), "u1", Check{Roles: []string{RoleCityAgent}, RequireAgentCity: true, Scope: Scope{CityID: "c1"}}); err != nil {
		t.Fatalf("initial require err = %v", err)
	}
	// 模拟撤权：remove active grant，下一次 Require 必须立即拒绝（无缓存）。
	store.grants["u1"] = nil
	_, err := a.Require(context.Background(), "u1", Check{Roles: []string{RoleCityAgent}, RequireAgentCity: true, Scope: Scope{CityID: "c1"}})
	if err == nil || err.Code != apperr.CodeForbidden {
		t.Fatalf("after revoke err = %v, want FORBIDDEN", err)
	}
}

func TestRequireStoreErrorReturns503(t *testing.T) {
	store := &memStore{listErr: errors.New("db down")}
	a := NewAuthorizer(store)
	_, err := a.Require(context.Background(), "u1", Check{Roles: []string{RolePlatformAdmin}})
	if err == nil || err.Code != apperr.CodeDependencyUnavailable || err.HTTPStatus != 503 {
		t.Fatalf("err = %v, want 503 DEPENDENCY_UNAVAILABLE", err)
	}
}

func TestRequireAgentCityStoreErrorReturns503(t *testing.T) {
	store := &memStore{
		grants:   map[string][]GrantRow{"u1": {grant("u1", RoleCityAgent, ScopeCity, "c1", "")}},
		agentErr: errors.New("boom"),
	}
	a := NewAuthorizer(store)
	_, err := a.Require(context.Background(), "u1", Check{Roles: []string{RoleCityAgent}, RequireAgentCity: true, Scope: Scope{CityID: "c1"}})
	if err == nil || err.Code != apperr.CodeDependencyUnavailable {
		t.Fatalf("err = %v, want 503 DEPENDENCY_UNAVAILABLE", err)
	}
}

func TestRequireNilAuthorizerAllows(t *testing.T) {
	var nilAuth *Authorizer
	if _, err := nilAuth.Require(context.Background(), "u1", Check{Roles: []string{RolePlatformAdmin}}); err != nil {
		t.Fatalf("nil authorizer err = %v", err)
	}
	a := NewDBAuthorizer(nil)
	if _, err := a.Require(context.Background(), "u1", Check{Roles: []string{RolePlatformAdmin}}); err != nil {
		t.Fatalf("nil db authorizer err = %v", err)
	}
}

func TestRequireEmptyUserUnauthenticated(t *testing.T) {
	a := NewAuthorizer(&memStore{})
	_, err := a.Require(context.Background(), "", Check{Roles: []string{RolePlatformAdmin}})
	if err == nil || err.Code != apperr.CodeUnauthenticated {
		t.Fatalf("err = %v, want UNAUTHENTICATED", err)
	}
}

func TestScopeMatches(t *testing.T) {
	cases := []struct {
		name   string
		grant  GrantRow
		scope  Scope
		expect bool
	}{
		{"platform covers any", GrantRow{Role: RolePlatformAdmin, ScopeType: ScopePlatform}, Scope{CityID: "c1", MerchantID: "m1"}, true},
		{"platform with scope id invalid", GrantRow{Role: RolePlatformAdmin, ScopeType: ScopePlatform, ScopeID: "x"}, Scope{}, false},
		{"city empty scope", GrantRow{Role: RoleCityAgent, ScopeType: ScopeCity, ScopeID: "c1"}, Scope{}, true},
		{"city same", GrantRow{Role: RoleCityAgent, ScopeType: ScopeCity, ScopeID: "c1"}, Scope{CityID: "c1"}, true},
		{"city other", GrantRow{Role: RoleCityAgent, ScopeType: ScopeCity, ScopeID: "c1"}, Scope{CityID: "c2"}, false},
		{"city merchant only", GrantRow{Role: RoleCityAgent, ScopeType: ScopeCity, ScopeID: "c1"}, Scope{MerchantID: "m1"}, false},
		{"merchant empty scope", GrantRow{Role: RoleMerchantOwner, ScopeType: ScopeMerchant, ScopeID: "m1"}, Scope{}, true},
		{"merchant same", GrantRow{Role: RoleMerchantOwner, ScopeType: ScopeMerchant, ScopeID: "m1"}, Scope{MerchantID: "m1"}, true},
		{"merchant other", GrantRow{Role: RoleMerchantOwner, ScopeType: ScopeMerchant, ScopeID: "m1"}, Scope{MerchantID: "m2"}, false},
		{"merchant city only", GrantRow{Role: RoleMerchantOwner, ScopeType: ScopeMerchant, ScopeID: "m1"}, Scope{CityID: "c1"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := scopeMatches(tc.grant, tc.scope); got != tc.expect {
				t.Errorf("scopeMatches = %v, want %v", got, tc.expect)
			}
		})
	}
}

func TestMergeScopeAndHelpers(t *testing.T) {
	got := MergeScope(Scope{CityID: "c1"}, Scope{CityID: "c2", MerchantID: "m1"})
	if got.CityID != "c2" || got.MerchantID != "m1" {
		t.Errorf("MergeScope = %#v", got)
	}
	if perms := SortedPermissions([]string{"b", "a"}); len(perms) != 2 || perms[0] != "a" {
		t.Errorf("SortedPermissions = %#v", perms)
	}
	if err := ValidateGrant(GrantRow{UserID: "u1", Role: RoleCustomer}); err != nil {
		t.Errorf("ValidateGrant valid = %v", err)
	}
	if err := ValidateGrant(GrantRow{UserID: "u1", Role: "bogus"}); err == nil {
		t.Errorf("ValidateGrant bogus role should fail")
	}
	if err := ValidateGrant(GrantRow{Role: RoleCustomer}); err == nil {
		t.Errorf("ValidateGrant empty user should fail")
	}
	if s := (&Decision{Allowed: true, Role: RoleMerchantOwner, Reason: "grant"}).String(); s != "allow:merchant_owner:grant" {
		t.Errorf("Decision.String = %q", s)
	}
	if s := (&Decision{Reason: DenyScope}).String(); s != "deny:scope_mismatch" {
		t.Errorf("Decision.String deny = %q", s)
	}
	if s := (*Decision)(nil).String(); s != "nil" {
		t.Errorf("nil Decision.String = %q", s)
	}
}

func TestParsePermissions(t *testing.T) {
	if got := parsePermissions(nil); got != nil {
		t.Errorf("nil = %#v", got)
	}
	if got := parsePermissions([]byte(`not-json`)); got != nil {
		t.Errorf("invalid = %#v", got)
	}
	if got := parsePermissions([]byte(`[]`)); got != nil {
		t.Errorf("empty = %#v", got)
	}
	got := parsePermissions([]byte(`[" trade.redeem ", "", "session.edit"]`))
	if len(got) != 2 || got[0] != "trade.redeem" || got[1] != "session.edit" {
		t.Errorf("parsed = %#v", got)
	}
}
