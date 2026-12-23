package app

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/ai"
	"github.com/imalvingao/DeliciousFood/services/api/internal/billing"
	"github.com/imalvingao/DeliciousFood/services/api/internal/channel"
	"github.com/imalvingao/DeliciousFood/services/api/internal/channelauth"
	"github.com/imalvingao/DeliciousFood/services/api/internal/channelauth/builtin"
	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
	"github.com/imalvingao/DeliciousFood/services/api/internal/ops"
	"github.com/imalvingao/DeliciousFood/services/api/internal/org"
	"github.com/imalvingao/DeliciousFood/services/api/internal/payment"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/clock"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/featureflag"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/storage"
	"github.com/imalvingao/DeliciousFood/services/api/internal/social"
	"github.com/imalvingao/DeliciousFood/services/api/internal/trade"
	"github.com/imalvingao/DeliciousFood/services/api/internal/user"
)

// ReadyCheckFunc 与 httpapi.ReadyCheck 同义；此处保留以便 main 显式传入。
type ReadyCheckFunc = httpapi.ReadyCheck

// ServerDeps 是组合根使用的依赖集合。
type ServerDeps struct {
	DB           *gorm.DB
	Clock        clock.Clock
	ReadyTimeout time.Duration
	ReadyCheck   ReadyCheckFunc
	// 登录渠道配置与可选注入（测试用）；ChannelRegistry 非空时优先于默认适配器集合。
	WeChatAppID     string
	WeChatAppSecret string
	ChannelRegistry *channelauth.Registry

	// 预订/支付配置（T10）。
	AppEnv              string
	PaymentProvider     string
	PaymentTimeout      time.Duration
	MockPaymentSecret   string
	TokenSecret         string
	WeChatPaymentConfig payment.WechatConfig
	// 内容与社交域（T11）配置。
	FeatureFlags  *featureflag.Resolver
	BlobStore     string
	BlobDir       string
	S3Endpoint    string
	S3Bucket      string
	S3AccessKey   string
	S3SecretKey   string
	PublicBaseURL string
	// RedeemLandingBaseURL 是核销确认页落地地址前缀（空则回退 PublicBaseURL）。
	RedeemLandingBaseURL string
	// AI 域（T20）配置：AIProvider 为空时降级为模板化结果。
	AIProvider         string
	AIAPIBase          string
	AIAPIKey           string
	AIModel            string
	AIDailyQuota       int
	AITimeout          time.Duration
	AIProviderOverride ai.Provider
}

// Server 组合 org/user 模块处理器并实现 httpapi.ServerInterface：
// 未覆写的方法由内嵌的 httpapi.Unimplemented 返回 501 NOT_IMPLEMENTED。
type Server struct {
	httpapi.Unimplemented
	org        *org.Handler
	user       *user.Handler
	trade      *trade.Handler
	ops        *ops.Handler
	payment    *payment.Handler
	billing    *billing.Handler
	social     *social.Handler
	channel    *channel.Handler
	channelSvc *channel.Service
	ai         *ai.Handler
	blob       storage.BlobStore
	ready      ReadyCheckFunc
}

var _ httpapi.ServerInterface = (*Server)(nil)

// NewServer 显式构造并装配 org/user 模块（repo → service → handler）。
// 事务、审计与错误映射均在模块内部完成；所有依赖显式传入，无全局单例。
func NewServer(deps ServerDeps) *Server {
	clk := deps.Clock
	if clk == nil {
		clk = clock.System{}
	}
	orgRepo := org.NewRepo(deps.DB)
	orgSvc := org.NewService(orgRepo, deps.DB, clk)
	userRepo := user.NewRepo(deps.DB)
	reg := deps.ChannelRegistry
	if reg == nil {
		reg = builtin.NewDefaultRegistry(builtin.WeChatConfig{AppID: deps.WeChatAppID, AppSecret: deps.WeChatAppSecret})
	}
	userSvc := user.NewServiceWithOptions(userRepo, deps.DB, clk, user.ServiceOptions{Registry: reg})
	tradeRepo := trade.NewRepo(deps.DB)
	tradeSvc := trade.NewService(tradeRepo, deps.DB, clk)
	opsRepo := ops.NewRepo(deps.DB)
	opsSvc := ops.NewService(opsRepo, deps.DB, clk)
	paymentRepo := payment.NewRepo(deps.DB)
	paymentSvc := payment.NewService(paymentRepo, tradeRepo, tradeSvc, deps.DB, clk, payment.Options{
		AppEnv:         deps.AppEnv,
		Provider:       deps.PaymentProvider,
		PaymentTimeout: deps.PaymentTimeout,
		MockSecret:     deps.MockPaymentSecret,
		TokenSecret:    deps.TokenSecret,
		WeChat:         deps.WeChatPaymentConfig,
	})

	billingRepo := billing.NewRepo(deps.DB)
	billingSvc := billing.NewService(billingRepo, deps.DB, clk, nil, billing.Options{WorkerID: "api"})
	paymentSvc.SetRefundSuccessHook(func(ctx context.Context, tx *gorm.DB, ev payment.RefundSuccessEvent) error {
		return billingSvc.HandleRefundSuccess(ctx, tx, billing.RefundSuccessEvent{
			MerchantID: ev.MerchantID,
			BookingID:  ev.BookingID,
			SessionID:  ev.SessionID,
			RefundID:   ev.RefundID,
			PaymentID:  ev.PaymentID,
			AmountFen:  ev.AmountFen,
			Now:        ev.Now,
		})
	})

	// 内容与社交域（T11）：功能开关解析器、对象存储与分享令牌签名密钥。
	flags := deps.FeatureFlags
	if flags == nil && deps.DB != nil {
		flags = featureflag.NewResolver(deps.DB, nil)
	}
	var blobStore storage.BlobStore
	if strings.EqualFold(strings.TrimSpace(deps.BlobStore), "s3") {
		blobStore = storage.NewS3Store(deps.S3Endpoint, deps.S3Bucket, deps.S3AccessKey, deps.S3SecretKey, deps.PublicBaseURL)
	} else {
		blobStore = storage.NewLocalStore(deps.BlobDir, deps.TokenSecret, deps.PublicBaseURL)
	}
	socialSvc := social.NewService(social.NewRepo(deps.DB), deps.DB, clk, tradeRepo, social.Options{
		Flags:         flags,
		Store:         blobStore,
		ShareSecret:   deps.TokenSecret,
		PublicBaseURL: deps.PublicBaseURL,
		Access:        userSvc,
	})
	// 订单详情聚合需要回显评价：由 social 域提供按订单查询评价的实现。
	paymentSvc.SetBookingReviewLoader(socialSvc)
	// 渠道矩阵与分发域（T18）：适配器边界、内容授权、分发任务状态机与归因。
	channelSvc := channel.NewService(channel.NewRepo(deps.DB), deps.DB, clk, channel.Options{
		Flags:         flags,
		Access:        userSvc,
		CityAccess:    opsSvc,
		ShareSecret:   deps.TokenSecret,
		PublicBaseURL: deps.PublicBaseURL,
		WeChatConfig:  deps.WeChatPaymentConfig,
	})

	aiSvc := ai.NewService(ai.NewRepo(deps.DB), deps.DB, clk, ai.Options{
		Flags:           flags,
		Provider:        deps.AIProviderOverride,
		ProviderName:    deps.AIProvider,
		APIBase:         deps.AIAPIBase,
		APIKey:          deps.AIAPIKey,
		Model:           deps.AIModel,
		DailyQuota:      deps.AIDailyQuota,
		ProviderTimeout: deps.AITimeout,
	})

	timeout := deps.ReadyTimeout
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	check := deps.ReadyCheck
	if check == nil && deps.DB != nil {
		check = func(ctx context.Context) error { return db.Ping(ctx, deps.DB, timeout) }
	}
	landingBase := deps.RedeemLandingBaseURL
	if landingBase == "" {
		landingBase = deps.PublicBaseURL
	}
	return &Server{
		org:        org.NewHandler(orgSvc),
		user:       user.NewHandler(userSvc),
		trade:      trade.NewHandler(tradeSvc, userSvc),
		ops:        ops.NewHandler(opsSvc),
		payment:    payment.NewHandler(paymentSvc, userSvc, landingBase),
		billing:    billing.NewHandler(billingSvc, userSvc, opsSvc),
		social:     social.NewHandler(socialSvc),
		channel:    channel.NewHandler(channelSvc),
		channelSvc: channelSvc,
		ai:         ai.NewHandler(aiSvc),
		blob:       blobStore,
		ready:      check,
	}
}

// BlobStore 返回内容域使用的对象存储实例（供 main 装配本地直传路由）。
func (s *Server) BlobStore() storage.BlobStore { return s.blob }

// ChannelService 返回渠道域服务实例（供 worker/集成测试装配分发发布消费）。
func (s *Server) ChannelService() *channel.Service { return s.channelSvc }

// AIService 返回 AI 域服务（供测试/后台任务装配使用）。
func (s *Server) AIService() *ai.Service { return s.ai.Service() }

// ---- 健康检查（与 httpapi.defaultServer 行为一致） ----

// GetHealthz 存活探针：不检查外部依赖，恒返回 200 {"status":"ok"}。
func (s *Server) GetHealthz(c *gin.Context) {
	c.JSON(http.StatusOK, httpapi.HealthResponse{Status: httpapi.HealthResponseStatusOk})
}

// GetReadyz 就绪探针：DB 可用 200 {"status":"ok","checks":{"db":"ok"}}；否则 503 统一错误体。
func (s *Server) GetReadyz(c *gin.Context) {
	if s.ready == nil {
		c.JSON(http.StatusOK, httpapi.ReadyResponse{Status: httpapi.ReadyResponseStatusOk, Checks: map[string]string{}})
		return
	}
	if err := s.ready(c.Request.Context()); err != nil {
		httpapi.WriteError(c, apperr.DependencyUnavailable("依赖服务不可用").WithDetails(map[string]any{
			"checks": map[string]string{"db": "unavailable"},
		}))
		return
	}
	c.JSON(http.StatusOK, httpapi.ReadyResponse{Status: httpapi.ReadyResponseStatusOk, Checks: map[string]string{"db": "ok"}})
}

// ---- org 模块转发 ----

func (s *Server) GetCities(c *gin.Context) { s.org.GetCities(c) }
func (s *Server) GetAdminCities(c *gin.Context, p httpapi.GetAdminCitiesParams) {
	s.org.GetAdminCities(c, p)
}
func (s *Server) PostAdminCities(c *gin.Context) { s.org.PostAdminCities(c) }
func (s *Server) PatchAdminCity(c *gin.Context, id string) {
	s.org.PatchAdminCity(c, id)
}
func (s *Server) GetAdminMerchants(c *gin.Context, p httpapi.GetAdminMerchantsParams) {
	s.org.GetAdminMerchants(c, p)
}
func (s *Server) GetAdminMerchant(c *gin.Context, id string) {
	s.org.GetAdminMerchant(c, id)
}
func (s *Server) PostAdminMerchants(c *gin.Context) { s.org.PostAdminMerchants(c) }
func (s *Server) PatchAdminMerchant(c *gin.Context, id string) {
	s.org.PatchAdminMerchant(c, id)
}
func (s *Server) PostAdminMerchantBindAgent(c *gin.Context, id string) {
	s.org.PostAdminMerchantBindAgent(c, id)
}
func (s *Server) PostAdminMerchantTransferCity(c *gin.Context, id string) {
	s.org.PostAdminMerchantTransferCity(c, id)
}
func (s *Server) GetMerchant(c *gin.Context, id string) { s.org.GetMerchant(c, id) }

func (s *Server) GetAdminAgents(c *gin.Context, p httpapi.GetAdminAgentsParams) {
	s.org.GetAdminAgents(c, p)
}
func (s *Server) PostAdminAgents(c *gin.Context) { s.org.PostAdminAgents(c) }
func (s *Server) PatchAdminAgent(c *gin.Context, id string) {
	s.org.PatchAdminAgent(c, id)
}
func (s *Server) PostAdminAgentCities(c *gin.Context, id string) {
	s.org.PostAdminAgentCities(c, id)
}
func (s *Server) DeleteAdminAgentCity(c *gin.Context, id string, cityID string) {
	s.org.DeleteAdminAgentCity(c, id, cityID)
}
func (s *Server) GetAdminFeatureFlags(c *gin.Context, p httpapi.GetAdminFeatureFlagsParams) {
	s.org.GetAdminFeatureFlags(c, p)
}
func (s *Server) PutAdminFeatureFlags(c *gin.Context) { s.org.PutAdminFeatureFlags(c) }
func (s *Server) GetAdminFeatureFlagHistory(c *gin.Context, p httpapi.GetAdminFeatureFlagHistoryParams) {
	s.org.GetAdminFeatureFlagHistory(c, p)
}
func (s *Server) PostAdminFeatureFlagKill(c *gin.Context) {
	s.org.PostAdminFeatureFlagKill(c)
}
func (s *Server) PostAdminFeatureFlagRollback(c *gin.Context, id string) {
	s.org.PostAdminFeatureFlagRollback(c, id)
}
func (s *Server) GetAdminPilotWhitelist(c *gin.Context, p httpapi.GetAdminPilotWhitelistParams) {
	s.org.GetAdminPilotWhitelist(c, p)
}
func (s *Server) PostAdminPilotWhitelist(c *gin.Context) {
	s.org.PostAdminPilotWhitelist(c)
}
func (s *Server) DeleteAdminPilotWhitelist(c *gin.Context, p httpapi.DeleteAdminPilotWhitelistParams) {
	s.org.DeleteAdminPilotWhitelist(c, p)
}
func (s *Server) GetAdminAuditLogs(c *gin.Context, p httpapi.GetAdminAuditLogsParams) {
	s.org.GetAdminAuditLogs(c, p)
}

// ---- user 模块转发 ----

func (s *Server) GetAuthMe(c *gin.Context)     { s.user.GetAuthMe(c) }
func (s *Server) PostAuthLogin(c *gin.Context) { s.user.PostAuthLogin(c) }
func (s *Server) PostAuthLogout(c *gin.Context) {
	s.user.PostAuthLogout(c)
}
func (s *Server) GetAuthIdentities(c *gin.Context) { s.user.GetAuthIdentities(c) }
func (s *Server) DeleteAuthIdentity(c *gin.Context, id string) {
	s.user.DeleteAuthIdentity(c, id)
}
func (s *Server) PostAuthBind(c *gin.Context) { s.user.PostAuthBind(c) }
func (s *Server) GetUsersMeFollows(c *gin.Context, p httpapi.GetUsersMeFollowsParams) {
	s.user.GetUsersMeFollows(c, p)
}
func (s *Server) PostMerchantFollow(c *gin.Context, id string) {
	s.user.PostMerchantFollow(c, id)
}
func (s *Server) DeleteMerchantFollow(c *gin.Context, id string) {
	s.user.DeleteMerchantFollow(c, id)
}
func (s *Server) GetMerchantProfile(c *gin.Context) { s.user.GetMerchantProfile(c) }
func (s *Server) PatchMerchantProfile(c *gin.Context) {
	s.user.PatchMerchantProfile(c)
}
func (s *Server) GetMerchantStaff(c *gin.Context) { s.user.GetMerchantStaff(c) }
func (s *Server) PostMerchantStaff(c *gin.Context) {
	s.user.PostMerchantStaff(c)
}
func (s *Server) PatchMerchantStaff(c *gin.Context, id string) {
	s.user.PatchMerchantStaff(c, id)
}
func (s *Server) DeleteMerchantStaff(c *gin.Context, id string) {
	s.user.DeleteMerchantStaff(c, id)
}
func (s *Server) GetAdminUsers(c *gin.Context, p httpapi.GetAdminUsersParams) {
	s.user.GetAdminUsers(c, p)
}
func (s *Server) PostAdminUserFreeze(c *gin.Context, id string) {
	s.user.PostAdminUserFreeze(c, id)
}
func (s *Server) PostAdminUserUnfreeze(c *gin.Context, id string) {
	s.user.PostAdminUserUnfreeze(c, id)
}
func (s *Server) PostAdminUserGrant(c *gin.Context, id string) {
	s.user.PostAdminUserGrant(c, id)
}
func (s *Server) GetAdminRoleGrants(c *gin.Context, p httpapi.GetAdminRoleGrantsParams) {
	s.user.GetAdminRoleGrants(c, p)
}
func (s *Server) PostAdminRoleGrants(c *gin.Context) {
	s.user.PostAdminRoleGrants(c)
}
func (s *Server) PostAdminRoleGrantRevoke(c *gin.Context, id string) {
	s.user.PostAdminRoleGrantRevoke(c, id)
}

// ---- ops 模块转发 ----

func (s *Server) GetAdminOperatingTemplates(c *gin.Context, p httpapi.GetAdminOperatingTemplatesParams) {
	s.ops.GetAdminOperatingTemplates(c, p)
}
func (s *Server) PostAdminOperatingTemplates(c *gin.Context) { s.ops.PostAdminOperatingTemplates(c) }
func (s *Server) PostAdminOperatingTemplatePublish(c *gin.Context, id string) {
	s.ops.PostAdminOperatingTemplatePublish(c, id)
}
func (s *Server) PostAdminOperatingTemplateArchive(c *gin.Context, id string) {
	s.ops.PostAdminOperatingTemplateArchive(c, id)
}
func (s *Server) GetAgentDashboard(c *gin.Context) { s.ops.GetAgentDashboard(c) }
func (s *Server) GetAgentCities(c *gin.Context)    { s.ops.GetAgentCities(c) }
func (s *Server) GetAgentMerchants(c *gin.Context, p httpapi.GetAgentMerchantsParams) {
	s.ops.GetAgentMerchants(c, p)
}
func (s *Server) GetAgentMerchant(c *gin.Context, id string) { s.ops.GetAgentMerchant(c, id) }
func (s *Server) GetAgentLeads(c *gin.Context, p httpapi.GetAgentLeadsParams) {
	s.ops.GetAgentLeads(c, p)
}
func (s *Server) PostAgentLeads(c *gin.Context)                  { s.ops.PostAgentLeads(c) }
func (s *Server) GetAgentLead(c *gin.Context, id string)         { s.ops.GetAgentLead(c, id) }
func (s *Server) PatchAgentLead(c *gin.Context, id string)       { s.ops.PatchAgentLead(c, id) }
func (s *Server) PostAgentLeadStage(c *gin.Context, id string)   { s.ops.PostAgentLeadStage(c, id) }
func (s *Server) PostAgentLeadConvert(c *gin.Context, id string) { s.ops.PostAgentLeadConvert(c, id) }
func (s *Server) GetAgentTemplates(c *gin.Context, p httpapi.GetAgentTemplatesParams) {
	s.ops.GetAgentTemplates(c, p)
}
func (s *Server) GetAgentTrainingTasks(c *gin.Context, p httpapi.GetAgentTrainingTasksParams) {
	s.ops.GetAgentTrainingTasks(c, p)
}
func (s *Server) PostAgentTrainingTasks(c *gin.Context) { s.ops.PostAgentTrainingTasks(c) }
func (s *Server) PatchAgentTrainingTask(c *gin.Context, id string) {
	s.ops.PatchAgentTrainingTask(c, id)
}
func (s *Server) GetAgentInspections(c *gin.Context, p httpapi.GetAgentInspectionsParams) {
	s.ops.GetAgentInspections(c, p)
}
func (s *Server) PostAgentInspections(c *gin.Context) { s.ops.PostAgentInspections(c) }
func (s *Server) GetAgentServiceTickets(c *gin.Context, p httpapi.GetAgentServiceTicketsParams) {
	s.ops.GetAgentServiceTickets(c, p)
}
func (s *Server) PostAgentServiceTickets(c *gin.Context) { s.ops.PostAgentServiceTickets(c) }
func (s *Server) PatchAgentServiceTicket(c *gin.Context, id string) {
	s.ops.PatchAgentServiceTicket(c, id)
}

// ---- trade 模块转发 ----

func (s *Server) GetMerchantDishes(c *gin.Context, p httpapi.GetMerchantDishesParams) {
	s.trade.GetMerchantDishes(c, p)
}
func (s *Server) PostMerchantDishes(c *gin.Context) { s.trade.PostMerchantDishes(c) }
func (s *Server) PatchMerchantDish(c *gin.Context, id string) {
	s.trade.PatchMerchantDish(c, id)
}
func (s *Server) PatchMerchantSessionMenuItem(c *gin.Context, id string) {
	s.trade.PatchMerchantSessionMenuItem(c, id)
}
func (s *Server) GetMerchantSessions(c *gin.Context, p httpapi.GetMerchantSessionsParams) {
	s.trade.GetMerchantSessions(c, p)
}
func (s *Server) PostMerchantSessions(c *gin.Context) { s.trade.PostMerchantSessions(c) }
func (s *Server) PostMerchantSessionsCopy(c *gin.Context) {
	s.trade.PostMerchantSessionsCopy(c)
}
func (s *Server) GetMerchantSession(c *gin.Context, id string) {
	s.trade.GetMerchantSession(c, id)
}
func (s *Server) PatchMerchantSession(c *gin.Context, id string) {
	s.trade.PatchMerchantSession(c, id)
}
func (s *Server) PostMerchantSessionCancel(c *gin.Context, id string) {
	s.trade.PostMerchantSessionCancel(c, id)
}
func (s *Server) PatchMerchantSessionLocation(c *gin.Context, id string) {
	s.trade.PatchMerchantSessionLocation(c, id)
}
func (s *Server) GetMerchantSessionPrepSummary(c *gin.Context, id string) {
	s.trade.GetMerchantSessionPrepSummary(c, id)
}
func (s *Server) PostMerchantSessionPublish(c *gin.Context, id string) {
	s.trade.PostMerchantSessionPublish(c, id)
}
func (s *Server) GetMerchantTimeSlots(c *gin.Context, p httpapi.GetMerchantTimeSlotsParams) {
	s.trade.GetMerchantTimeSlots(c, p)
}
func (s *Server) PatchMerchantTimeSlots(c *gin.Context) { s.trade.PatchMerchantTimeSlots(c) }
func (s *Server) GetPublicMerchantSessions(c *gin.Context, id string, p httpapi.GetPublicMerchantSessionsParams) {
	s.trade.GetPublicMerchantSessions(c, id, p)
}
func (s *Server) GetPublicMerchantSession(c *gin.Context, id string, sid string) {
	s.trade.GetPublicMerchantSession(c, id, sid)
}
func (s *Server) GetMerchantToday(c *gin.Context, id string) { s.trade.GetMerchantToday(c, id) }
func (s *Server) PostBookingAcknowledgeChange(c *gin.Context, id string) {
	s.trade.PostBookingAcknowledgeChange(c, id)
}
func (s *Server) PostBookingRefund(c *gin.Context, id string, p httpapi.PostBookingRefundParams) {
	s.trade.PostBookingRefund(c, id, p)
}

// ---- payment / booking / redemption / reconcile 模块转发（T10） ----

func (s *Server) PostBookings(c *gin.Context, p httpapi.PostBookingsParams) {
	s.payment.PostBookings(c, p)
}
func (s *Server) GetBookings(c *gin.Context, p httpapi.GetBookingsParams) {
	s.payment.GetBookings(c, p)
}
func (s *Server) GetBooking(c *gin.Context, id string) { s.payment.GetBooking(c, id) }
func (s *Server) PostBookingRedeem(c *gin.Context, id string) {
	s.payment.PostBookingRedeem(c, id)
}
func (s *Server) PostBookingRedeemToken(c *gin.Context, id string) {
	s.payment.PostBookingRedeemToken(c, id)
}
func (s *Server) PostBookingCancel(c *gin.Context, id string) {
	s.payment.PostBookingCancel(c, id)
}
func (s *Server) PostPaymentCallback(c *gin.Context, provider string) {
	s.payment.PostPaymentCallback(c, provider)
}
func (s *Server) PostRefundCallback(c *gin.Context, provider string) {
	s.payment.PostRefundCallback(c, provider)
}
func (s *Server) PostPaymentMockConfirm(c *gin.Context, id string) {
	s.payment.PostPaymentMockConfirm(c, id)
}
func (s *Server) GetPayment(c *gin.Context, id string) { s.payment.GetPayment(c, id) }
func (s *Server) GetMerchantOrders(c *gin.Context, p httpapi.GetMerchantOrdersParams) {
	s.payment.GetMerchantOrders(c, p)
}
func (s *Server) PostMerchantOrderConfirm(c *gin.Context, id string) {
	s.payment.PostMerchantOrderConfirm(c, id)
}
func (s *Server) GetMerchantRedemptionLookup(c *gin.Context, p httpapi.GetMerchantRedemptionLookupParams) {
	s.payment.GetMerchantRedemptionLookup(c, p)
}
func (s *Server) PostMerchantRedemptions(c *gin.Context) {
	s.payment.PostMerchantRedemptions(c)
}
func (s *Server) GetAdminReconcileCases(c *gin.Context, p httpapi.GetAdminReconcileCasesParams) {
	s.payment.GetAdminReconcileCases(c, p)
}
func (s *Server) PostAdminReconcileCaseResolve(c *gin.Context, id string) {
	s.payment.PostAdminReconcileCaseResolve(c, id)
}
func (s *Server) GetAdminBookings(c *gin.Context, p httpapi.GetAdminBookingsParams) {
	s.payment.GetAdminBookings(c, p)
}
func (s *Server) PostAdminBookingRefund(c *gin.Context, id string, p httpapi.PostAdminBookingRefundParams) {
	s.payment.PostAdminBookingRefund(c, id, p)
}
func (s *Server) GetAdminOutboxTasks(c *gin.Context, p httpapi.GetAdminOutboxTasksParams) {
	s.payment.GetAdminOutboxTasks(c, p)
}

// ---- billing 模块转发（T15：营业日账单、费率版本、调整与代理收益账本） ----

func (s *Server) GetAdminAgentLedger(c *gin.Context, p httpapi.GetAdminAgentLedgerParams) {
	s.billing.GetAdminAgentLedger(c, p)
}
func (s *Server) PostAdminAgentLedgerConfirm(c *gin.Context, id string) {
	s.billing.PostAdminAgentLedgerConfirm(c, id)
}
func (s *Server) PostAdminAgentLedgerSettle(c *gin.Context, id string) {
	s.billing.PostAdminAgentLedgerSettle(c, id)
}
func (s *Server) GetAdminBills(c *gin.Context, p httpapi.GetAdminBillsParams) {
	s.billing.GetAdminBills(c, p)
}
func (s *Server) PostAdminBillAdjust(c *gin.Context, id string) {
	s.billing.PostAdminBillAdjust(c, id)
}
func (s *Server) PostAdminBillConfirm(c *gin.Context, id string) {
	s.billing.PostAdminBillConfirm(c, id)
}
func (s *Server) PostAdminBillMarkPaid(c *gin.Context, id string) {
	s.billing.PostAdminBillMarkPaid(c, id)
}
func (s *Server) PostAdminBillWaive(c *gin.Context, id string) {
	s.billing.PostAdminBillWaive(c, id)
}
func (s *Server) GetAdminTariffs(c *gin.Context)  { s.billing.GetAdminTariffs(c) }
func (s *Server) PostAdminTariffs(c *gin.Context) { s.billing.PostAdminTariffs(c) }
func (s *Server) GetAgentRevenue(c *gin.Context, p httpapi.GetAgentRevenueParams) {
	s.billing.GetAgentRevenue(c, p)
}
func (s *Server) PostAgentRevenueSettlementRequests(c *gin.Context) {
	s.billing.PostAgentRevenueSettlementRequests(c)
}
func (s *Server) GetMerchantBills(c *gin.Context, p httpapi.GetMerchantBillsParams) {
	s.billing.GetMerchantBills(c, p)
}

// ---- 内容与社交域转发（T11） ----

func (s *Server) GetPublicMerchantContents(c *gin.Context, id string, p httpapi.GetPublicMerchantContentsParams) {
	s.social.GetPublicMerchantContents(c, id, p)
}
func (s *Server) GetContent(c *gin.Context, p httpapi.GetContentParams) { s.social.GetContent(c, p) }
func (s *Server) PostContent(c *gin.Context)                            { s.social.PostContent(c) }
func (s *Server) PatchContent(c *gin.Context, id string)                { s.social.PatchContent(c, id) }
func (s *Server) PostContentReactions(c *gin.Context, id string) {
	s.social.PostContentReactions(c, id)
}
func (s *Server) DeleteContentReactions(c *gin.Context, id string) {
	s.social.DeleteContentReactions(c, id)
}
func (s *Server) GetMerchantContents(c *gin.Context, p httpapi.GetMerchantContentsParams) {
	s.social.GetMerchantContents(c, p)
}
func (s *Server) PostMerchantContents(c *gin.Context) { s.social.PostMerchantContents(c) }
func (s *Server) PatchMerchantContent(c *gin.Context, id string) {
	s.social.PatchMerchantContent(c, id)
}
func (s *Server) DeleteMerchantContent(c *gin.Context, id string) {
	s.social.DeleteMerchantContent(c, id)
}
func (s *Server) PostMerchantContentPostReviewReply(c *gin.Context, id string, reviewId string) {
	s.social.PostMerchantContentPostReviewReply(c, id, reviewId)
}
func (s *Server) PostMerchantMediaUploadUrl(c *gin.Context) { s.social.PostMerchantMediaUploadUrl(c) }
func (s *Server) PostMerchantMediaComplete(c *gin.Context, id string) {
	s.social.PostMerchantMediaComplete(c, id)
}
func (s *Server) GetMerchantReviews(c *gin.Context, p httpapi.GetMerchantReviewsParams) {
	s.social.GetMerchantReviews(c, p)
}
func (s *Server) PostMerchantReviewReply(c *gin.Context, id string) {
	s.social.PostMerchantReviewReply(c, id)
}
func (s *Server) PostMerchantReviewReport(c *gin.Context, id string) {
	s.social.PostMerchantReviewReport(c, id)
}
func (s *Server) PostBookingReview(c *gin.Context, id string)       { s.social.PostBookingReview(c, id) }
func (s *Server) PostReviewReactions(c *gin.Context, id string)     { s.social.PostReviewReactions(c, id) }
func (s *Server) GetIdeas(c *gin.Context, p httpapi.GetIdeasParams) { s.social.GetIdeas(c, p) }
func (s *Server) PostIdeas(c *gin.Context)                          { s.social.PostIdeas(c) }
func (s *Server) GetIdea(c *gin.Context, id string)                 { s.social.GetIdea(c, id) }
func (s *Server) PostIdeaVotes(c *gin.Context, id string)           { s.social.PostIdeaVotes(c, id) }
func (s *Server) DeleteIdeaVotes(c *gin.Context, id string)         { s.social.DeleteIdeaVotes(c, id) }
func (s *Server) PostIdeaComments(c *gin.Context, id string)        { s.social.PostIdeaComments(c, id) }
func (s *Server) GetMerchantIdeas(c *gin.Context, p httpapi.GetMerchantIdeasParams) {
	s.social.GetMerchantIdeas(c, p)
}
func (s *Server) PostMerchantIdeaReply(c *gin.Context, id string) {
	s.social.PostMerchantIdeaReply(c, id)
}
func (s *Server) PostMerchantIdeaAccept(c *gin.Context, id string) {
	s.social.PostMerchantIdeaAccept(c, id)
}
func (s *Server) PostMerchantIdeaReject(c *gin.Context, id string) {
	s.social.PostMerchantIdeaReject(c, id)
}
func (s *Server) PostMerchantIdeaTrial(c *gin.Context, id string) {
	s.social.PostMerchantIdeaTrial(c, id)
}
func (s *Server) PostMerchantIdeaLaunch(c *gin.Context, id string) {
	s.social.PostMerchantIdeaLaunch(c, id)
}
func (s *Server) PostMerchantShareCards(c *gin.Context) { s.social.PostMerchantShareCards(c) }
func (s *Server) PostShareCardResolve(c *gin.Context, token string) {
	s.social.PostShareCardResolve(c, token)
}
func (s *Server) PostShareEvents(c *gin.Context)       { s.social.PostShareEvents(c) }
func (s *Server) PostModerationReports(c *gin.Context) { s.social.PostModerationReports(c) }
func (s *Server) PostModerationCaseAppeal(c *gin.Context, id string) {
	s.social.PostModerationCaseAppeal(c, id)
}
func (s *Server) GetModerationMine(c *gin.Context, p httpapi.GetModerationMineParams) {
	s.social.GetModerationMine(c, p)
}
func (s *Server) GetAdminModerationCases(c *gin.Context, p httpapi.GetAdminModerationCasesParams) {
	s.social.GetAdminModerationCases(c, p)
}
func (s *Server) PostAdminModerationCaseResolve(c *gin.Context, id string) {
	s.social.PostAdminModerationCaseResolve(c, id)
}
func (s *Server) PostAdminModerationCaseAppealDecide(c *gin.Context, id string) {
	s.social.PostAdminModerationCaseAppealDecide(c, id)
}
func (s *Server) GetAdminContents(c *gin.Context, p httpapi.GetAdminContentsParams) {
	s.social.GetAdminContents(c, p)
}
func (s *Server) PostAdminContentReview(c *gin.Context, id string) {
	s.social.PostAdminContentReview(c, id)
}
func (s *Server) PostShareCards(c *gin.Context) { s.social.PostShareCards(c) }

// ---- 渠道矩阵与分发域转发（T18） ----

func (s *Server) GetChannels(c *gin.Context) { s.channel.GetChannels(c) }
func (s *Server) GetChannelAccounts(c *gin.Context, p httpapi.GetChannelAccountsParams) {
	s.channel.GetChannelAccounts(c, p)
}
func (s *Server) PostChannelAccounts(c *gin.Context) { s.channel.PostChannelAccounts(c) }
func (s *Server) PatchChannelAccount(c *gin.Context, id string) {
	s.channel.PatchChannelAccount(c, id)
}
func (s *Server) PostChannelAccountRevoke(c *gin.Context, id string) {
	s.channel.PostChannelAccountRevoke(c, id)
}
func (s *Server) GetMerchantChannelAccounts(c *gin.Context) {
	s.channel.GetMerchantChannelAccounts(c)
}
func (s *Server) PostMerchantChannelAccounts(c *gin.Context) {
	s.channel.PostMerchantChannelAccounts(c)
}
func (s *Server) GetAgentChannelAccounts(c *gin.Context, p httpapi.GetAgentChannelAccountsParams) {
	s.channel.GetAgentChannelAccounts(c, p)
}
func (s *Server) PostAgentChannelAccounts(c *gin.Context) {
	s.channel.PostAgentChannelAccounts(c)
}
func (s *Server) GetContentLicenses(c *gin.Context, p httpapi.GetContentLicensesParams) {
	s.channel.GetContentLicenses(c, p)
}
func (s *Server) PostContentLicense(c *gin.Context, id string) {
	s.channel.PostContentLicense(c, id)
}
func (s *Server) PostContentLicenseRevoke(c *gin.Context, id string) {
	s.channel.PostContentLicenseRevoke(c, id)
}
func (s *Server) GetContentPool(c *gin.Context, p httpapi.GetContentPoolParams) {
	s.channel.GetContentPool(c, p)
}
func (s *Server) GetAgentContentPool(c *gin.Context, p httpapi.GetAgentContentPoolParams) {
	s.channel.GetAgentContentPool(c, p)
}
func (s *Server) GetDistributionTasks(c *gin.Context, p httpapi.GetDistributionTasksParams) {
	s.channel.GetDistributionTasks(c, p)
}
func (s *Server) PostDistributionTasks(c *gin.Context) {
	s.channel.PostDistributionTasks(c)
}
func (s *Server) PostAgentDistributionTasks(c *gin.Context) {
	s.channel.PostAgentDistributionTasks(c)
}
func (s *Server) GetDistributionTask(c *gin.Context, id string) {
	s.channel.GetDistributionTask(c, id)
}
func (s *Server) PatchDistributionTask(c *gin.Context, id string) {
	s.channel.PatchDistributionTask(c, id)
}
func (s *Server) PostDistributionTaskSubmit(c *gin.Context, id string) {
	s.channel.PostDistributionTaskSubmit(c, id)
}
func (s *Server) PostDistributionTaskWithdraw(c *gin.Context, id string) {
	s.channel.PostDistributionTaskWithdraw(c, id)
}
func (s *Server) PostDistributionTaskManualPublish(c *gin.Context, id string) {
	s.channel.PostDistributionTaskManualPublish(c, id)
}
func (s *Server) GetDistributionTaskAttribution(c *gin.Context, id string) {
	s.channel.GetDistributionTaskAttribution(c, id)
}
func (s *Server) GetAdminDistributionTasks(c *gin.Context, p httpapi.GetAdminDistributionTasksParams) {
	s.channel.GetAdminDistributionTasks(c, p)
}
func (s *Server) PostAdminDistributionTaskApprove(c *gin.Context, id string) {
	s.channel.PostAdminDistributionTaskApprove(c, id)
}
func (s *Server) PostAdminDistributionTaskReject(c *gin.Context, id string) {
	s.channel.PostAdminDistributionTaskReject(c, id)
}

// ---- AI 与知识库模块转发 ----

func (s *Server) PostAiAdvice(c *gin.Context) { s.ai.PostAiAdvice(c) }
func (s *Server) GetAiAdvice(c *gin.Context, p httpapi.GetAiAdviceParams) {
	s.ai.GetAiAdvice(c, p)
}
func (s *Server) GetAiAdviceDetail(c *gin.Context, id string)    { s.ai.GetAiAdviceDetail(c, id) }
func (s *Server) PostAiAdviceApprove(c *gin.Context, id string)  { s.ai.PostAiAdviceApprove(c, id) }
func (s *Server) PostAiAdviceReject(c *gin.Context, id string)   { s.ai.PostAiAdviceReject(c, id) }
func (s *Server) PostAiAdviceFeedback(c *gin.Context, id string) { s.ai.PostAiAdviceFeedback(c, id) }
func (s *Server) GetAiStatus(c *gin.Context)                     { s.ai.GetAiStatus(c) }
func (s *Server) GetKnowledgeEntries(c *gin.Context, p httpapi.GetKnowledgeEntriesParams) {
	s.ai.GetKnowledgeEntries(c, p)
}
func (s *Server) GetAdminKnowledgeEntries(c *gin.Context, p httpapi.GetAdminKnowledgeEntriesParams) {
	s.ai.GetAdminKnowledgeEntries(c, p)
}
func (s *Server) PostAdminKnowledgeEntries(c *gin.Context) { s.ai.PostAdminKnowledgeEntries(c) }
func (s *Server) PostAdminKnowledgeEntryReview(c *gin.Context, id string) {
	s.ai.PostAdminKnowledgeEntryReview(c, id)
}
func (s *Server) PostAdminKnowledgeEntryPublish(c *gin.Context, id string) {
	s.ai.PostAdminKnowledgeEntryPublish(c, id)
}
func (s *Server) PostAdminKnowledgeEntryArchive(c *gin.Context, id string) {
	s.ai.PostAdminKnowledgeEntryArchive(c, id)
}
