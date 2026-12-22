package social

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/audit"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/clock"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/dberr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/featureflag"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/idgen"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/storage"
	"github.com/imalvingao/DeliciousFood/services/api/internal/trade"
	"github.com/imalvingao/DeliciousFood/services/api/internal/user"
)

// AccessResolver 解析当前会话用户的平台/商户授权（由 *user.Service 实现）。
type AccessResolver interface {
	AuthorizePlatformAdmin(ctx context.Context, userID string) error
	ResolveMerchantAccess(ctx context.Context, userID string) (*user.MerchantAccess, error)
}

// Options 是内容与社交域的依赖选项。
type Options struct {
	Flags         *featureflag.Resolver
	Store         storage.BlobStore
	ShareSecret   string
	PublicBaseURL string
	Access        AccessResolver
}

// Actor 是执行写操作的主体信息（来自认证会话）。
type Actor struct {
	UserID    string
	Role      string
	RequestID string
	IP        string
}

func (a Actor) event(scopeType, scopeID, action, targetType, targetID string, before, after any) audit.Event {
	role := a.Role
	if role == "" {
		role = user.RoleCustomer
	}
	return audit.Event{
		ActorID:    a.UserID,
		ActorType:  audit.ActorTypeUser,
		ActorRole:  role,
		ScopeType:  scopeType,
		ScopeID:    scopeID,
		Action:     action,
		TargetType: targetType,
		TargetID:   targetID,
		Before:     before,
		After:      after,
		RequestID:  a.RequestID,
		IP:         a.IP,
	}
}

// Service 是内容与社交域的业务服务。
type Service struct {
	repo        *Repo
	gdb         *gorm.DB
	clk         clock.Clock
	trade       *trade.Repo
	access      AccessResolver
	flags       *featureflag.Resolver
	store       storage.BlobStore
	shareSecret string
	publicBase  string
}

// NewService 构造内容与社交域服务。
func NewService(repo *Repo, gdb *gorm.DB, clk clock.Clock, tradeRepo *trade.Repo, opts Options) *Service {
	if clk == nil {
		clk = clock.System{}
	}
	if tradeRepo == nil && gdb != nil {
		tradeRepo = trade.NewRepo(gdb)
	}
	store := opts.Store
	if store == nil {
		store = storage.NewLocalStore("", "", opts.PublicBaseURL)
	}
	secret := strings.TrimSpace(opts.ShareSecret)
	if secret == "" {
		secret = "deliciousfood-dev-share-token-secret"
	}
	return &Service{
		repo:        repo,
		gdb:         gdb,
		clk:         clk,
		trade:       tradeRepo,
		access:      opts.Access,
		flags:       opts.Flags,
		store:       store,
		shareSecret: secret,
		publicBase:  strings.TrimRight(strings.TrimSpace(opts.PublicBaseURL), "/"),
	}
}

// Store 返回对象存储（供装配层/测试访问）。
func (s *Service) Store() storage.BlobStore { return s.store }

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

func (s *Service) checkFeature(ctx context.Context, scope featureflag.Scope, key string) *apperr.E {
	if s.flags == nil {
		return nil
	}
	_, appErr := s.flags.Check(ctx, scope, key)
	return appErr
}

func (s *Service) featureEnabled(ctx context.Context, scope featureflag.Scope, key string) bool {
	if s.flags == nil {
		return true
	}
	return s.flags.Enabled(ctx, scope, key)
}

func (s *Service) resolveMerchantAccess(ctx context.Context, userID string) (*user.MerchantAccess, *apperr.E) {
	if s.access == nil {
		return nil, apperr.Forbidden("没有操作权限")
	}
	access, err := s.access.ResolveMerchantAccess(ctx, userID)
	if err != nil {
		return nil, apperr.From(err)
	}
	if access == nil || access.MerchantID == "" {
		return nil, apperr.Forbidden("没有操作权限")
	}
	return access, nil
}

func (s *Service) requireAdmin(ctx context.Context, userID string) *apperr.E {
	if s.access == nil {
		return apperr.Forbidden("没有操作权限")
	}
	if err := s.access.AuthorizePlatformAdmin(ctx, userID); err != nil {
		return apperr.From(err)
	}
	return nil
}

func hasContentPermission(access *user.MerchantAccess) bool {
	if access == nil {
		return false
	}
	if access.IsOwner() {
		return true
	}
	for _, p := range access.Permissions {
		if p == user.PermContentPublish {
			return true
		}
	}
	return false
}

func requireContentPermission(access *user.MerchantAccess) *apperr.E {
	if !hasContentPermission(access) {
		return apperr.Forbidden("没有操作权限")
	}
	return nil
}

func requireOwnerAccess(access *user.MerchantAccess) *apperr.E {
	if access == nil || !access.IsOwner() {
		return apperr.Forbidden("没有操作权限")
	}
	return nil
}

func (s *Service) merchantRow(ctx context.Context, merchantID string) (*trade.MerchantRow, *apperr.E) {
	if s.trade == nil {
		return nil, apperr.Internal("")
	}
	m, err := s.trade.GetMerchantRow(ctx, merchantID)
	if err != nil {
		return nil, dbErr(err)
	}
	if m == nil {
		return nil, apperr.NotFound("商户不存在")
	}
	return m, nil
}

func merchantScope(m *trade.MerchantRow) featureflag.Scope {
	if m == nil {
		return featureflag.Scope{}
	}
	return featureflag.Scope{CityID: m.CityID, MerchantID: m.ID}
}

// hashUserRef 将用户/访客标识哈希为 64 位十六进制引用（不落原始 openid/手机号）。
func hashUserRef(prefix, raw string) string {
	sum := sha256.Sum256([]byte(prefix + ":" + raw))
	return hex.EncodeToString(sum[:])
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// ---- 审核处置所需的归一化逻辑（纯函数，便于单测） ----

// moderationOutcome 描述一次审核/申诉裁决对工单字段与目标对象的效果。
type moderationOutcome struct {
	DBStatus     string // moderation_case.status
	Resolution   string // moderation_case.resolution
	TargetEffect string // hide / reject_content / restore / none
}

// normalizeModerationResolution 归一化审核/申诉裁决输入（纯函数）。
func normalizeModerationResolution(resolution string) (moderationOutcome, bool) {
	switch strings.TrimSpace(resolution) {
	case "uphold":
		return moderationOutcome{DBStatus: ModerationStatusUpheld, Resolution: ResolutionUphold, TargetEffect: "hide"}, true
	case "hide":
		return moderationOutcome{DBStatus: ModerationStatusResolved, Resolution: ResolutionHide, TargetEffect: "hide"}, true
	case "reject":
		return moderationOutcome{DBStatus: ModerationStatusRejected, Resolution: ResolutionReject, TargetEffect: "restore"}, true
	case "restore":
		return moderationOutcome{DBStatus: ModerationStatusResolved, Resolution: ResolutionRestore, TargetEffect: "restore"}, true
	case "approve":
		return moderationOutcome{DBStatus: ModerationStatusResolved, Resolution: ResolutionRestore, TargetEffect: "restore"}, true
	case "reject_content":
		return moderationOutcome{DBStatus: ModerationStatusRejected, Resolution: ResolutionReject, TargetEffect: "reject_content"}, true
	default:
		return moderationOutcome{}, false
	}
}

// normalizeContentReviewResolution 归一化内容审核结论（纯函数）。
func normalizeContentReviewResolution(resolution string) (reviewStatus string, outcome moderationOutcome, ok bool) {
	switch strings.TrimSpace(resolution) {
	case "approve", "restore":
		o, _ := normalizeModerationResolution("approve")
		return ContentReviewApproved, o, true
	case "hide", "uphold":
		o, _ := normalizeModerationResolution("hide")
		return ContentReviewHidden, o, true
	case "reject", "reject_content":
		o, _ := normalizeModerationResolution("reject_content")
		return ContentReviewRejected, o, true
	default:
		return "", moderationOutcome{}, false
	}
}

// canTransitionIdea 判断共创提议状态机是否允许 from → to（纯函数）。
func canTransitionIdea(from, to string) bool {
	switch to {
	case IdeaStatusAccepted, IdeaStatusRejected:
		return from == IdeaStatusSubmitted || from == IdeaStatusUnderReview
	case IdeaStatusTrial:
		return from == IdeaStatusAccepted
	case IdeaStatusLaunched:
		return from == IdeaStatusAccepted || from == IdeaStatusTrial
	default:
		return false
	}
}

func truncateStr(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}

func truncateTarget(id string) string { return truncateStr(id, 64) }

func newID() string { return idgen.New() }

func jsonUnmarshal(raw []byte, v any) error { return json.Unmarshal(raw, v) }

// appendProgress 追加一条进展记录（JSON 数组，最多保留最近 50 条）。
func appendProgress(existing []byte, entry map[string]any) []byte {
	var list []map[string]any
	if len(existing) > 0 {
		_ = jsonUnmarshal(existing, &list)
	}
	list = append(list, entry)
	if len(list) > 50 {
		list = list[len(list)-50:]
	}
	return marshalJSON(list)
}
