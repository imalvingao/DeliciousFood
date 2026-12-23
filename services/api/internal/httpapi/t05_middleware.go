package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/audit"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/authz"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/featureflag"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/pilot"
)

// 本文件实现 T05 的四个请求处理中间件（顺序固定，见 router.go）：
//
//	Auth → RouteAuthorizer → FeatureGuard → PilotWhitelist → Audit → Idempotency → handler
//
// 约定：
//   - 所有中间件在对应依赖为 nil 时完全 no-op（nil-safe），保证无 DB 的契约测试与 /healthz 可用；
//   - 授权失败（403 FORBIDDEN）早于功能开关（403 FEATURE_DISABLED），开关失败早于白名单；
//   - 归属（merchant_id/city_id）只取自路径参数与已认证会话/授权范围，绝不取自请求体；
//   - 越权尝试（authz.denied）、开关拒绝（feature_flag.denied）、白名单拒绝（pilot_whitelist.denied）
//     与写请求统一访问审计均写入 audit_log（actor/scope/action/target/time/request_id/ip）。

const (
	ctxAuthzDecision = "multica.authz.decision"
	ctxFeatureEval   = "multica.feature.eval"
	// 审计 target_id 列宽 64。
	auditTargetMaxLen = 64
)

// PilotChecker 是试点白名单校验依赖（*pilot.Checker 实现；单测可注入替身）。
type PilotChecker interface {
	Enabled(ctx context.Context, scope featureflag.Scope) bool
	Check(ctx context.Context, scope featureflag.Scope, subj pilot.Subject) *apperr.E
	EnsureUser(ctx context.Context, userID, note, addedBy string) error
}

var _ PilotChecker = (*pilot.Checker)(nil)

// authzDecisionFrom 返回 RouteAuthorizer 写入的授权决策。
func authzDecisionFrom(c *gin.Context) (*authz.Decision, bool) {
	if v, ok := c.Get(ctxAuthzDecision); ok {
		if d, ok := v.(*authz.Decision); ok && d != nil {
			return d, true
		}
	}
	return nil, false
}

func isPublicOperation(method, route string) bool {
	_, ok := PublicOperations[method+" "+route]
	return ok
}

func truncateTarget(s string) string {
	if len(s) <= auditTargetMaxLen {
		return s
	}
	return s[:auditTargetMaxLen]
}

// recordAudit 在请求事务之外写一条独立审计（gdb 为 nil 或写入失败时静默忽略，不阻断主流程）。
func recordAudit(c *gin.Context, gdb *gorm.DB, event audit.Event) {
	if gdb == nil {
		return
	}
	event.RequestID = RequestIDFrom(c)
	if event.IP == "" {
		event.IP = c.ClientIP()
	}
	if event.ActorType == "" {
		event.ActorType = audit.ActorTypeUser
	}
	_ = audit.RecordStandalone(c.Request.Context(), gdb, event)
}

// ---- 路由授权规则 ----

// routeAuthzRule 返回路由的授权要求；ok=false 表示该路由仅需任意有效会话（customer 默认具备）。
// 规则按路由前缀与方法映射（角色与权限口径见架构 §3.1）。
func routeAuthzRule(method, route string) (authz.Check, bool) {
	switch {
	case route == "":
		return authz.Check{}, false
	case strings.HasPrefix(route, "/v1/admin/"):
		return adminRouteRule(method, route), true
	case strings.HasPrefix(route, "/v1/agent/"):
		return authz.Check{
			Roles:              []string{authz.RoleCityOperator, authz.RoleCityAgent},
			AllowPlatformAdmin: true,
			RequireAgentCity:   true,
		}, true
	case strings.HasPrefix(route, "/v1/merchant/"):
		return merchantRouteRule(method, route), true
	default:
		return authz.Check{}, false
	}
}

func adminRouteRule(method, route string) authz.Check {
	chk := authz.Check{Roles: []string{authz.RolePlatformAdmin}}
	switch {
	case strings.HasPrefix(route, "/v1/admin/feature-flags") || route == "/v1/admin/pilot-whitelist":
		chk.Permission = authz.PermFlagManage
	case strings.HasPrefix(route, "/v1/admin/bills") || strings.HasPrefix(route, "/v1/admin/tariffs"):
		chk.Permission = authz.PermBillingManage
	case strings.HasPrefix(route, "/v1/admin/agents") && method != http.MethodGet:
		chk.Permission = authz.PermAgentGrant
	case strings.HasPrefix(route, "/v1/admin/role-grants"):
		chk.Permission = authz.PermAgentGrant
	case strings.HasPrefix(route, "/v1/admin/users/") && method != http.MethodGet:
		// /v1/admin/users/:id/freeze|unfreeze|grant
		chk.Permission = authz.PermAgentGrant
	}
	return chk
}

func merchantRouteRule(method, route string) authz.Check {
	both := authz.Check{Roles: []string{authz.RoleMerchantOwner, authz.RoleMerchantStaff}}
	ownerOnly := authz.Check{Roles: []string{authz.RoleMerchantOwner}}
	if method == http.MethodGet {
		if route == "/v1/merchant/redemptions/lookup" {
			return authz.Check{
				Roles:              []string{authz.RoleMerchantOwner, authz.RoleMerchantStaff},
				Permission:         authz.PermTradeRedeem,
				AllowPlatformAdmin: false,
			}
		}
		return both
	}
	withPerm := func(perm string) authz.Check {
		c := both
		c.Permission = perm
		return c
	}
	switch {
	case route == "/v1/merchant/profile" || strings.HasPrefix(route, "/v1/merchant/staff"):
		return ownerOnly
	case route == "/v1/merchant/redemptions" || route == "/v1/merchant/redemptions/lookup" ||
		route == "/v1/merchant/orders/:id/confirm":
		return withPerm(authz.PermTradeRedeem)
	case strings.HasPrefix(route, "/v1/merchant/contents") ||
		route == "/v1/merchant/content-posts/:id/reviews/:reviewId/reply" ||
		strings.HasPrefix(route, "/v1/merchant/media/") ||
		route == "/v1/merchant/share-cards" ||
		route == "/v1/merchant/reviews/:id/reply" || route == "/v1/merchant/reviews/:id/report":
		return withPerm(authz.PermContentPublish)
	case strings.HasPrefix(route, "/v1/merchant/sessions") || strings.HasPrefix(route, "/v1/merchant/time-slots") ||
		strings.HasPrefix(route, "/v1/merchant/session-menu-items") || strings.HasPrefix(route, "/v1/merchant/dishes"):
		return withPerm(authz.PermSessionEdit)
	case strings.HasPrefix(route, "/v1/merchant/ideas/") || route == "/v1/merchant/channel-accounts":
		return ownerOnly
	default:
		// 未知的商户写接口：按最小权限仅 owner 可调用。
		return ownerOnly
	}
}

// RouteAuthorizer 中间件：Authz.Require(permission, scope) 路由级权限校验。
//
// 仅对 OpenAPI 受保护操作生效；authorizer 为 nil 时 no-op。通过后把授权决策写入请求上下文供
// FeatureGuard / Audit 复用；拒绝返回 403 FORBIDDEN 并写 authz.denied 审计。
func RouteAuthorizer(authorizer *authz.Authorizer, gdb *gorm.DB) gin.HandlerFunc {
	if authorizer == nil {
		return func(c *gin.Context) { c.Next() }
	}
	return func(c *gin.Context) {
		route := c.FullPath()
		method := c.Request.Method
		key := method + " " + route
		if route == "" {
			c.Next()
			return
		}
		if _, ok := AllOperations[key]; !ok {
			c.Next()
			return
		}
		if _, public := PublicOperations[key]; public {
			c.Next()
			return
		}
		sess, ok := SessionFrom(c)
		if !ok || sess == nil || sess.UserID == "" {
			respondError(c, apperr.Unauthenticated("缺少认证令牌"))
			return
		}
		chk, needsRole := routeAuthzRule(method, route)
		if needsRole {
			dec, appErr := authorizer.Require(c.Request.Context(), sess.UserID, chk)
			if appErr != nil {
				recordAudit(c, gdb, audit.Event{
					ActorID:    sess.UserID,
					ActorType:  audit.ActorTypeUser,
					ActorRole:  primaryRole(sess),
					Action:     "authz.denied",
					TargetType: "route",
					TargetID:   truncateTarget(key),
					After: map[string]any{
						"method":     method,
						"route":      route,
						"permission": chk.Permission,
						"roles":      chk.Roles,
						"reason":     denyReason(dec),
					},
				})
				respondError(c, appErr)
				return
			}
			if dec != nil {
				c.Set(ctxAuthzDecision, dec)
			}
		}
		c.Next()
	}
}

func primaryRole(sess *Session) string {
	if sess == nil || len(sess.Roles) == 0 {
		return ""
	}
	return sess.Roles[0]
}

func denyReason(dec *authz.Decision) string {
	if dec == nil {
		return authz.DenyNoGrant
	}
	return dec.Reason
}

// ---- 功能开关守卫 ----

// featureScopeForRequest 解析请求的作用域（仅来自授权决策与路径参数，不取自请求体）。
func featureScopeForRequest(c *gin.Context) featureflag.Scope {
	sc := featureflag.Scope{}
	if d, ok := authzDecisionFrom(c); ok {
		switch d.ScopeType {
		case authz.ScopeMerchant:
			sc.MerchantID = d.ScopeID
		case authz.ScopeCity:
			sc.CityID = d.ScopeID
		}
	}
	route := c.FullPath()
	id := c.Param("id")
	if id != "" && (strings.HasPrefix(route, "/v1/merchants/") ||
		strings.HasPrefix(route, "/v1/admin/merchants/") ||
		route == "/v1/agent/merchants/:id") {
		sc.MerchantID = id
	}
	return sc
}

// peekJSONField 读取 JSON 对象请求体的单个字符串字段并恢复请求体供后续 handler 读取。
// 请求体为空/非法时返回空串（交由 handler 返回 400）。
func peekJSONField(c *gin.Context, field string) string {
	if c.Request == nil || c.Request.Body == nil {
		return ""
	}
	raw, err := io.ReadAll(io.LimitReader(c.Request.Body, 1<<20))
	_ = c.Request.Body.Close()
	c.Request.Body = io.NopCloser(bytes.NewReader(raw))
	if err != nil || len(raw) == 0 {
		return ""
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return ""
	}
	v, ok := obj[field]
	if !ok {
		return ""
	}
	var s string
	if err := json.Unmarshal(v, &s); err != nil {
		return ""
	}
	return strings.TrimSpace(s)
}

func dynamicFeatureKey(c *gin.Context, dyn featureflag.Dynamic) string {
	switch dyn {
	case featureflag.DynamicAIAdvice:
		return featureflag.AIAdviceKey(peekJSONField(c, "assistant_type"))
	case featureflag.DynamicLoginProvider:
		return featureflag.ExternalLoginKey(peekJSONField(c, "provider"))
	default:
		return ""
	}
}

// FeatureGuard 中间件：按路由策略（feature_key + bypass_on_disable + 动作类型）判定功能开关。
//
// resolver 为 nil 时 no-op。关闭（或 killed）返回 403 FEATURE_DISABLED（details.feature_key）并写
// feature_flag.denied 审计；权利保留动作（bypass_on_disable）放行。
func FeatureGuard(resolver *featureflag.Resolver, gdb *gorm.DB) gin.HandlerFunc {
	if resolver == nil {
		return func(c *gin.Context) { c.Next() }
	}
	return func(c *gin.Context) {
		route := c.FullPath()
		method := c.Request.Method
		if route == "" {
			c.Next()
			return
		}
		if _, ok := AllOperations[method+" "+route]; !ok {
			c.Next()
			return
		}
		policy, configured := featureflag.PolicyFor(method, route)
		if !configured || (policy.Key == "" && len(policy.ExtraKeys) == 0 && len(policy.AnyOfKeys) == 0 && policy.Dynamic == featureflag.DynamicNone) {
			c.Next()
			return
		}
		scope := featureScopeForRequest(c)
		dynKey := dynamicFeatureKey(c, policy.Dynamic)
		ev := policy.Evaluate(c.Request.Context(), resolver, scope, dynKey)
		if ev.Allowed {
			evCopy := ev
			c.Set(ctxFeatureEval, &evCopy)
			c.Next()
			return
		}
		sess, _ := SessionFrom(c)
		actorID := ""
		actorRole := ""
		if sess != nil {
			actorID = sess.UserID
			actorRole = primaryRole(sess)
		}
		scopeType, scopeID := auditScope(scope)
		recordAudit(c, gdb, audit.Event{
			ActorID:    actorID,
			ActorType:  audit.ActorTypeUser,
			ActorRole:  actorRole,
			ScopeType:  scopeType,
			ScopeID:    scopeID,
			Action:     "feature_flag.denied",
			TargetType: "route",
			TargetID:   truncateTarget(method + " " + route),
			After: map[string]any{
				"feature_key": ev.DeniedKey,
				"killed":      ev.Killed,
				"method":      method,
				"route":       route,
				"action":      string(policy.Action),
			},
		})
		respondError(c, apperr.FeatureDisabled(ev.DeniedKey, ""))
	}
}

// FeatureEvaluationFrom 返回 FeatureGuard 写入的功能开关判定结果。
func FeatureEvaluationFrom(c *gin.Context) (*featureflag.Evaluation, bool) {
	if c == nil {
		return nil, false
	}
	if v, ok := c.Get(ctxFeatureEval); ok {
		if ev, ok := v.(*featureflag.Evaluation); ok && ev != nil {
			return ev, true
		}
	}
	return nil, false
}

// TrialNoPaymentFrom 判断本次请求是否按“无款试预约”例外放行
// （trade.payment=false 且 booking.trial_no_payment=true）。
func TrialNoPaymentFrom(c *gin.Context) bool {
	ev, ok := FeatureEvaluationFrom(c)
	if !ok || ev == nil {
		return false
	}
	return ev.TrialNoPayment
}

func auditScope(sc featureflag.Scope) (scopeType, scopeID string) {
	switch {
	case sc.MerchantID != "":
		return "merchant", sc.MerchantID
	case sc.CityID != "":
		return "city", sc.CityID
	default:
		return "", ""
	}
}

// ---- 试点白名单 ----

// pilotGatedRoute 判断该受保护路由是否属于顾客入口/下单类动作（需白名单校验）。
// 公开浏览接口与员工/管理接口不走顾客白名单；商户/城市/平台角色会话始终放行。
func pilotGatedRoute(method, route string) bool {
	key := method + " " + route
	switch key {
	case "GET /v1/bookings", "POST /v1/bookings", "POST /v1/bookings/:id/review",
		"POST /v1/ideas", "POST /v1/ideas/:id/comments", "POST /v1/ideas/:id/votes", "DELETE /v1/ideas/:id/votes",
		"POST /v1/merchants/:id/follow", "DELETE /v1/merchants/:id/follow",
		"POST /v1/content/:id/reactions", "DELETE /v1/content/:id/reactions",
		"POST /v1/reviews/:id/reactions",
		"POST /v1/moderation/reports", "POST /v1/moderation/cases/:id/appeal", "GET /v1/moderation/mine",
		"POST /v1/share-events":
		return true
	default:
		return false
	}
}

const shareResolveRoute = "POST /v1/share-cards/:token/resolve"

func isPrivilegedSession(sess *Session) bool {
	if sess == nil {
		return false
	}
	return sess.HasRole(authz.RolePlatformAdmin, authz.RoleCityOperator, authz.RoleCityAgent,
		authz.RoleMerchantOwner, authz.RoleMerchantStaff)
}

func pilotScopeForRequest(c *gin.Context) featureflag.Scope {
	sc := featureflag.Scope{}
	route := c.FullPath()
	id := c.Param("id")
	if id != "" && strings.HasPrefix(route, "/v1/merchants/") {
		sc.MerchantID = id
	}
	if d, ok := authzDecisionFrom(c); ok && d.ScopeType == authz.ScopeMerchant {
		sc.CityID = ""
	}
	return sc
}

// PilotWhitelist 中间件：pilot.whitelist_only=true 时校验顾客入口/下单白名单，并支持分享 token 入口自动放行。
//
// checker 为 nil 时 no-op。未命中返回 403 WHITELIST_REQUIRED 并写 pilot_whitelist.denied 审计。
func PilotWhitelist(checker PilotChecker, auth TokenResolver, gdb *gorm.DB) gin.HandlerFunc {
	if checker == nil {
		return func(c *gin.Context) { c.Next() }
	}
	return func(c *gin.Context) {
		route := c.FullPath()
		method := c.Request.Method
		if route == "" {
			c.Next()
			return
		}
		key := method + " " + route
		if _, ok := AllOperations[key]; !ok {
			c.Next()
			return
		}
		// 分享 token 入口：携带有效令牌的已登录用户自动加入白名单并允许进入。
		if key == shareResolveRoute {
			if sess, ok := resolveOptionalSession(c, auth); ok {
				if err := checker.EnsureUser(c.Request.Context(), sess.UserID, "share_token_entry", ""); err == nil {
					recordAudit(c, gdb, audit.Event{
						ActorID:    sess.UserID,
						ActorType:  audit.ActorTypeUser,
						ActorRole:  primaryRole(sess),
						Action:     "pilot_whitelist.auto_add",
						TargetType: "pilot_whitelist",
						TargetID:   truncateTarget(sess.UserID),
						After: map[string]any{
							"scope_type": "user",
							"scope_id":   sess.UserID,
							"note":       "share_token_entry",
						},
					})
				}
			}
			c.Next()
			return
		}
		if !pilotGatedRoute(method, route) {
			c.Next()
			return
		}
		sess, ok := SessionFrom(c)
		if !ok || sess == nil || sess.UserID == "" {
			c.Next()
			return
		}
		if isPrivilegedSession(sess) {
			c.Next()
			return
		}
		scope := pilotScopeForRequest(c)
		if !checker.Enabled(c.Request.Context(), scope) {
			c.Next()
			return
		}
		if appErr := checker.Check(c.Request.Context(), scope, pilot.Subject{
			UserID:     sess.UserID,
			MerchantID: scope.MerchantID,
			CityID:     scope.CityID,
		}); appErr != nil {
			scopeType, scopeID := auditScope(scope)
			recordAudit(c, gdb, audit.Event{
				ActorID:    sess.UserID,
				ActorType:  audit.ActorTypeUser,
				ActorRole:  primaryRole(sess),
				ScopeType:  scopeType,
				ScopeID:    scopeID,
				Action:     "pilot_whitelist.denied",
				TargetType: "route",
				TargetID:   truncateTarget(key),
				After: map[string]any{
					"method": method,
					"route":  route,
					"reason": "whitelist_required",
				},
			})
			respondError(c, appErr)
			return
		}
		c.Next()
	}
}

// resolveOptionalSession 尝试解析公开路由上的可选 Bearer 会话（失败不报错）。
func resolveOptionalSession(c *gin.Context, auth TokenResolver) (*Session, bool) {
	if auth == nil || c.Request == nil {
		return nil, false
	}
	token, ok := bearerToken(c.GetHeader("Authorization"))
	if !ok {
		return nil, false
	}
	sess, err := auth.Resolve(c.Request.Context(), token)
	if err != nil || sess == nil || sess.UserID == "" {
		return nil, false
	}
	return sess, true
}

// ---- 统一访问审计 ----

// Audit 中间件：对受保护的写请求（POST/PUT/PATCH/DELETE）在成功（2xx）后写入统一访问审计
// （actor/scope/action/target/time/request_id/ip）。gdb 为 nil 时 no-op。
func Audit(gdb *gorm.DB) gin.HandlerFunc {
	if gdb == nil {
		return func(c *gin.Context) { c.Next() }
	}
	return func(c *gin.Context) {
		route := c.FullPath()
		method := c.Request.Method
		if route == "" || !isWriteMethod(method) {
			c.Next()
			return
		}
		key := method + " " + route
		if _, ok := AllOperations[key]; !ok {
			c.Next()
			return
		}
		if isPublicOperation(method, route) {
			c.Next()
			return
		}
		c.Next()
		status := c.Writer.Status()
		if status < http.StatusOK || status >= http.StatusMultipleChoices {
			return
		}
		sess, _ := SessionFrom(c)
		actorID := ""
		actorRole := ""
		if sess != nil {
			actorID = sess.UserID
			actorRole = primaryRole(sess)
		}
		scopeType, scopeID := "", ""
		if d, ok := authzDecisionFrom(c); ok {
			scopeType, scopeID = d.ScopeType, d.ScopeID
		}
		recordAudit(c, gdb, audit.Event{
			ActorID:    actorID,
			ActorType:  audit.ActorTypeUser,
			ActorRole:  actorRole,
			ScopeType:  scopeType,
			ScopeID:    scopeID,
			Action:     "http." + strings.ToLower(method),
			TargetType: "route",
			TargetID:   truncateTarget(key),
			After: map[string]any{
				"method": method,
				"route":  route,
				"status": status,
			},
		})
	}
}

func isWriteMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}
