package user

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	channel "github.com/imalvingao/DeliciousFood/services/api/internal/channel/loginadapter"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/audit"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/dberr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/idgen"
)

// SessionTTL 是会话令牌有效期（30 天）；每次有效使用滑动续期。
const SessionTTL = 30 * 24 * time.Hour

// 会话 client_type 取值（与迁移 CHECK 一致）。
const (
	ClientTypeCustomer = "customer"
	ClientTypeMerchant = "merchant"
	ClientTypeAdmin    = "admin"
)

// 身份提供方编码（与迁移 CHECK 及 OpenAPI 枚举一致）。
const (
	IdentityProviderPhone      = "phone"
	IdentityProviderWeChatMini = "wechat_miniapp"
	IdentityProviderWeChatOA   = "wechat_oa"
	IdentityProviderMock       = "mock"
	// LoginProviderWeChatMiniAlias 是架构 §3.1/§8.1 使用的微信小程序别名，归一为 wechat_miniapp 存储。
	LoginProviderWeChatMiniAlias = "wechat_mini"
)

// bcryptCost 与架构 §6.1/§8.1 一致：cost 12。
const bcryptCost = 12

// maxPasswordBytes 是 bcrypt 输入上限（72 字节）。
const maxPasswordBytes = 72

// ServiceOptions 是登录能力的可选依赖（渠道适配器注册表与限流器）。
// 未提供时使用默认适配器集合（含未配置的微信适配器）与进程内限流器。
type ServiceOptions struct {
	Registry *channel.Registry
	Limiter  *RateLimiter
}

// LoginInput 是登录服务的输入（HTTP 层已绑定请求体并补充来源信息）。
type LoginInput struct {
	Provider  string
	AppID     string
	Code      string
	Username  string
	Password  string
	Phone     string
	IP        string
	RequestID string
}

// LoginResult 是登录成功的结果（明文令牌仅在此返回，DB 仅存 SHA-256 摘要）。
type LoginResult struct {
	AccessToken string
	ExpiresAt   time.Time
	Me          AuthMe
}

// Login 执行登录并签发会话：
//   - provider=password：校验 user_identity(provider=password, app_id=”, external_subject=username) 的 bcrypt 凭据；
//   - provider=mock / wechat_miniapp / wechat_oa：经 ChannelAdapter.Login 换取 external_subject，首次登录创建 user + user_identity；
//   - 同一 (provider, app_id, external_subject) 重复登录复用同一用户，不重复建用户；
//   - 不同 provider 的相同昵称/头像绝不自动合并（每个 provider 身份独立建用户）；
//   - 冻结/非 active 用户拒绝登录；失败尝试触发限流（429 RATE_LIMITED）。
func (s *service) Login(ctx context.Context, in LoginInput) (*LoginResult, error) {
	provider := strings.TrimSpace(in.Provider)
	if provider == "" {
		return nil, validationErr("provider 不能为空", map[string]string{"provider": "必填"})
	}
	// 所有登录尝试均计入单 IP 限流（10 次 / 分钟）。
	if err := s.limiter.AllowIP(in.IP); err != nil {
		return nil, err
	}
	switch provider {
	case IdentityProviderPassword:
		return s.loginWithPassword(ctx, in)
	case IdentityProviderMock, IdentityProviderWeChatMini, IdentityProviderWeChatOA, LoginProviderWeChatMiniAlias:
		return s.loginWithChannel(ctx, in, provider)
	default:
		// 未知/未接入 provider（含 douyin/kuaishou/meituan 等外部渠道）明确报错，不降级为其他 provider。
		return nil, validationErr("不支持的登录方式", map[string]string{"provider": "仅支持 password/wechat_miniapp/mock"})
	}
}

// accountKey 构造账号失败计数键（按 provider + 账号标识区分，避免互相影响）。
func loginAccountKey(provider, account string) string {
	return provider + ":" + account
}

// loginWithPassword 处理账号密码登录。
func (s *service) loginWithPassword(ctx context.Context, in LoginInput) (*LoginResult, error) {
	username := strings.TrimSpace(in.Username)
	password := in.Password
	fields := map[string]string{}
	if username == "" {
		fields["username"] = "必填"
	}
	if password == "" {
		fields["password"] = "必填"
	}
	if len(fields) > 0 {
		return nil, validationErr("账号和密码不能为空", fields)
	}
	key := loginAccountKey(IdentityProviderPassword, strings.ToLower(username))
	if err := s.limiter.CheckAccount(key); err != nil {
		return nil, err
	}
	identity, err := s.repo.GetIdentityByKey(ctx, IdentityProviderPassword, "", username)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	if identity == nil || !verifyPasswordCredential(identity.CredentialJSON, password) {
		s.limiter.RecordAccountFailure(key)
		return nil, apperr.Unauthenticated("账号或密码错误")
	}
	u, err := s.repo.GetUserByID(ctx, identity.UserID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	if u == nil || u.Status != StatusActive {
		return nil, apperr.Unauthenticated("登录状态已失效")
	}
	s.limiter.ResetAccount(key)
	return s.issueSession(ctx, *u, providerAuditName(in.Provider), in.IP, in.RequestID)
}

// loginWithChannel 处理 mock / 微信类登录：经渠道适配器换取 external_subject，再按身份查找或创建用户。
func (s *service) loginWithChannel(ctx context.Context, in LoginInput, provider string) (*LoginResult, error) {
	appID := strings.TrimSpace(in.AppID)
	code := strings.TrimSpace(in.Code)
	if provider == IdentityProviderWeChatMini || provider == IdentityProviderWeChatOA || provider == LoginProviderWeChatMiniAlias {
		fields := map[string]string{}
		if appID == "" {
			fields["app_id"] = "必填"
		} else if runeLen(appID) > 64 {
			fields["app_id"] = "长度超出限制"
		}
		if code == "" {
			fields["code"] = "必填"
		}
		if len(fields) > 0 {
			return nil, validationErr("微信登录参数不完整", fields)
		}
	} else if code == "" {
		return nil, validationErr("授权码不能为空", map[string]string{"code": "必填"})
	}
	adapter, ok := s.registry.AdapterForLogin(provider)
	if !ok {
		return nil, validationErr("不支持的登录方式", map[string]string{"provider": "仅支持 password/wechat_miniapp/mock"})
	}
	res, err := adapter.Login(ctx, channel.LoginRequest{AppID: appID, Code: code})
	if err != nil {
		return nil, mapChannelError(err, "登录失败")
	}
	subject := strings.TrimSpace(res.ExternalSubject)
	if subject == "" {
		return nil, apperr.ChannelUnauthorized("渠道未返回有效身份标识")
	}
	identityProvider := normalizeIdentityProvider(provider)
	identity, err := s.repo.GetIdentityByKey(ctx, identityProvider, appID, subject)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	if identity == nil {
		identity, err = s.provisionChannelUser(ctx, identityProvider, appID, subject, res)
		if err != nil {
			return nil, err
		}
	}
	u, err := s.repo.GetUserByID(ctx, identity.UserID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	if u == nil || u.Status != StatusActive {
		return nil, apperr.Unauthenticated("登录状态已失效")
	}
	return s.issueSession(ctx, *u, providerAuditName(provider), in.IP, in.RequestID)
}

// provisionChannelUser 首次登录创建 user + user_identity（仅按 (provider, app_id, external_subject) 识别，
// 绝不按昵称/头像合并；union_id 仅存储，不用于自动合并）。并发重复首次登录由唯一约束兜底后回查。
func (s *service) provisionChannelUser(ctx context.Context, provider, appID, subject string, res channel.LoginResult) (*UserIdentity, error) {
	var out *UserIdentity
	err := db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		existing, err := s.repo.GetIdentityByKey(ctx, provider, appID, subject)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if existing != nil {
			out = existing
			return nil
		}
		now := s.now()
		userID := idgen.NewAt(now, nil)
		u := &User{
			ID:          userID,
			Status:      StatusActive,
			DisplayName: normalizeDisplayName(res.DisplayName),
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		if err := s.repo.CreateUser(ctx, u); err != nil {
			return dberr.Map(err, "", "")
		}
		row := &UserIdentity{
			ID:              idgen.NewAt(now, nil),
			UserID:          userID,
			Provider:        provider,
			AppID:           appID,
			ExternalSubject: subject,
			CreatedAt:       now,
			UpdatedAt:       now,
		}
		if uid := strings.TrimSpace(res.UnionID); uid != "" && runeLen(uid) <= 128 {
			row.UnionID = &uid
		}
		if err := s.repo.CreateIdentity(ctx, row); err != nil {
			if dberr.IsDuplicate(err) {
				// 并发首次登录：另一请求已创建身份，回查复用。
				again, qerr := s.repo.GetIdentityByKey(ctx, provider, appID, subject)
				if qerr != nil {
					return dberr.Map(qerr, "", "")
				}
				if again != nil {
					out = again
					return nil
				}
			}
			return dberr.Map(err, "", "")
		}
		ev := audit.Event{
			ActorID:    userID,
			ActorType:  audit.ActorTypeUser,
			ActorRole:  RoleCustomer,
			Action:     "auth.register",
			TargetType: EntityUser,
			TargetID:   userID,
			After: map[string]any{
				"provider":         provider,
				"identity_id":      row.ID,
				"created_by_login": true,
			},
		}
		if err := audit.Record(ctx, tx, ev); err != nil {
			return dberr.Map(err, "", "")
		}
		out = row
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// issueSession 签发会话令牌（32 字节随机 → 64 位十六进制明文仅返回客户端；DB 仅存 SHA-256 摘要），
// 并写入 auth.login 审计（不含手机号/openid/令牌明文）。
func (s *service) issueSession(ctx context.Context, u User, provider, ip, requestID string) (*LoginResult, error) {
	// GetAuthMe 计算角色与商户上下文；同时串行化后续 client_type 选择。
	me, err := s.GetAuthMe(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	token, err := generateSessionToken()
	if err != nil {
		return nil, apperr.Internal("生成会话令牌失败")
	}
	now := s.now()
	expiresAt := now.Add(SessionTTL)
	sess := &AuthSession{
		ID:         idgen.NewAt(now, nil),
		UserID:     u.ID,
		TokenHash:  HashSessionToken(token),
		ClientType: clientTypeForRoles(me.Roles),
		ExpiresAt:  expiresAt,
		LastSeenAt: &now,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	err = db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		tctx := db.TxContext(ctx, tx)
		if err := s.repo.CreateSession(tctx, sess); err != nil {
			return dberr.Map(err, "", "")
		}
		ev := audit.Event{
			ActorID:    u.ID,
			ActorType:  audit.ActorTypeUser,
			ActorRole:  primaryRole(me.Roles),
			Action:     "auth.login",
			TargetType: EntityUser,
			TargetID:   u.ID,
			After: map[string]any{
				"provider":    provider,
				"client_type": sess.ClientType,
				"session_id":  sess.ID,
			},
			RequestID: requestID,
			IP:        ip,
		}
		if err := audit.Record(tctx, tx, ev); err != nil {
			return dberr.Map(err, "", "")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &LoginResult{AccessToken: token, ExpiresAt: expiresAt, Me: *me}, nil
}

// ExchangeLoginCode 经渠道适配器用授权码换取并验证 external_subject（供 POST /v1/auth/bind 绑定微信类身份）。
// 缺配置/微信拒绝 code → CHANNEL_UNAUTHORIZED 503；参数不合法 → 400。
func (s *service) ExchangeLoginCode(ctx context.Context, provider, appID, code string) (string, error) {
	provider = strings.TrimSpace(provider)
	switch provider {
	case IdentityProviderWeChatMini, IdentityProviderWeChatOA, "wechat_mini":
	default:
		return "", validationErr("不支持的身份提供方", map[string]string{"provider": "仅支持 phone/wechat_miniapp/wechat_oa"})
	}
	appID = strings.TrimSpace(appID)
	code = strings.TrimSpace(code)
	fields := map[string]string{}
	if appID == "" {
		fields["app_id"] = "必填"
	} else if runeLen(appID) > 64 {
		fields["app_id"] = "长度超出限制"
	}
	if code == "" {
		fields["code"] = "必填"
	}
	if len(fields) > 0 {
		return "", validationErr("绑定参数不完整", fields)
	}
	adapter, ok := s.registry.AdapterForLogin(provider)
	if !ok {
		return "", validationErr("不支持的身份提供方", map[string]string{"provider": "仅支持 phone/wechat_miniapp/wechat_oa"})
	}
	res, err := adapter.Login(ctx, channel.LoginRequest{AppID: appID, Code: code})
	if err != nil {
		return "", mapChannelError(err, "身份验证失败")
	}
	subject := strings.TrimSpace(res.ExternalSubject)
	if subject == "" {
		return "", apperr.ChannelUnauthorized("渠道未返回有效身份标识")
	}
	return subject, nil
}

// mapChannelError 将渠道适配器错误映射为对外 apperr：缺配置/授权无效 → 503 CHANNEL_UNAUTHORIZED；
// 不支持 → 400；其余 apperr 原样透传（不泄漏底层细节）。
func mapChannelError(err error, msg string) *apperr.E {
	if err == nil {
		return nil
	}
	if errors.Is(err, channel.ErrUnauthorized) {
		return apperr.ChannelUnauthorized(msg)
	}
	if errors.Is(err, channel.ErrUnsupported) {
		return apperr.Validation("不支持的登录方式")
	}
	var ae *apperr.E
	if errors.As(err, &ae) && ae != nil {
		return ae
	}
	return apperr.DependencyUnavailable("渠道服务不可用")
}

// passwordCredential 是 user_identity.credential_json 的结构（与 seed 写入口径一致）。
type passwordCredential struct {
	Algo         string `json:"algo"`
	Cost         int    `json:"cost"`
	PasswordHash string `json:"password_hash"`
}

// verifyPasswordCredential 校验 bcrypt 凭据；任何异常（格式非法、算法不符、超长）均返回 false。
func verifyPasswordCredential(raw []byte, password string) bool {
	if len(raw) == 0 || password == "" || len(password) > maxPasswordBytes {
		return false
	}
	var cred passwordCredential
	if err := json.Unmarshal(raw, &cred); err != nil {
		return false
	}
	if !strings.EqualFold(strings.TrimSpace(cred.Algo), "bcrypt") || cred.PasswordHash == "" {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(cred.PasswordHash), []byte(password)) == nil
}

// generateSessionToken 生成 256 位随机令牌（64 位十六进制明文）。
func generateSessionToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// HashSessionToken 返回会话令牌的 SHA-256 十六进制摘要（与 app.HashToken / auth_session.token_hash 口径一致）。
func HashSessionToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// clientTypeForRoles 依据有效角色选择 auth_session.client_type（admin > merchant > customer）。
func clientTypeForRoles(roles []string) string {
	merchant := false
	for _, r := range roles {
		switch r {
		case RolePlatformAdmin:
			return ClientTypeAdmin
		case RoleMerchantOwner, RoleMerchantStaff:
			merchant = true
		}
	}
	if merchant {
		return ClientTypeMerchant
	}
	return ClientTypeCustomer
}

// primaryRole 返回审计用主角色（按 roleOrder 优先级）。
func primaryRole(roles []string) string {
	set := make(map[string]struct{}, len(roles))
	for _, r := range roles {
		set[r] = struct{}{}
	}
	for _, r := range roleOrder {
		if _, ok := set[r]; ok {
			return r
		}
	}
	return RoleCustomer
}

// normalizeDisplayName 归一渠道返回的展示名（限长 128 字符；空则 nil）。
func normalizeDisplayName(name string) *string {
	v := strings.TrimSpace(name)
	if v == "" {
		return nil
	}
	if runeLen(v) > maxNameLen {
		v = string([]rune(v)[:maxNameLen])
	}
	return &v
}

// normalizeIdentityProvider 将登录 provider 归一为 user_identity.provider 存储值。
func normalizeIdentityProvider(provider string) string {
	switch strings.TrimSpace(provider) {
	case "wechat_mini":
		return IdentityProviderWeChatMini
	default:
		return strings.TrimSpace(provider)
	}
}

// providerAuditName 返回审计记录中的登录方式（不包含任何 PII）。
func providerAuditName(provider string) string {
	return normalizeIdentityProvider(provider)
}
