package billing

import (
	"context"
	"math"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
	"github.com/imalvingao/DeliciousFood/services/api/internal/ops"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/user"
)

// AccessResolver 解析当前会话用户的平台管理员/商户授权（由 *user.Service 实现）。
type AccessResolver interface {
	AuthorizePlatformAdmin(ctx context.Context, userID string) error
	ResolveMerchantAccess(ctx context.Context, userID string) (*user.MerchantAccess, error)
}

// OpsAccessResolver 解析当前会话用户的运营/代理授权（由 ops.Service 实现）。
type OpsAccessResolver interface {
	ResolveAccess(ctx context.Context, userID string) (*ops.Access, error)
}

// Handler 是计费领域的 HTTP 处理器集合（由 internal/app 组合到 ServerInterface）。
type Handler struct {
	svc    *Service
	access AccessResolver
	ops    OpsAccessResolver
}

// NewHandler 构造计费 HTTP 处理器。
func NewHandler(svc *Service, access AccessResolver, opsAccess OpsAccessResolver) *Handler {
	return &Handler{svc: svc, access: access, ops: opsAccess}
}

func requireSession(c *gin.Context) (*httpapi.Session, *apperr.E) {
	sess, ok := httpapi.SessionFrom(c)
	if !ok || sess == nil || sess.UserID == "" {
		return nil, apperr.Unauthenticated("缺少认证令牌")
	}
	return sess, nil
}

func sessionActor(c *gin.Context, sess *httpapi.Session) Actor {
	role := ""
	if sess != nil && len(sess.Roles) > 0 {
		role = sess.Roles[0]
	}
	userID := ""
	if sess != nil {
		userID = sess.UserID
	}
	return Actor{
		UserID:    userID,
		Role:      role,
		RequestID: httpapi.RequestIDFrom(c),
		IP:        c.ClientIP(),
	}
}

func mapAccessError(err error) *apperr.E {
	if err == nil {
		return nil
	}
	if ae := apperr.From(err); ae != nil {
		return ae
	}
	return apperr.Forbidden("没有操作权限")
}

// requireAdmin 校验当前会话用户具备平台管理员授权（DB role_grant 为准）。
func (h *Handler) requireAdmin(c *gin.Context) (*httpapi.Session, Actor, *apperr.E) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		return nil, Actor{}, appErr
	}
	if h.access == nil {
		return nil, Actor{}, apperr.Forbidden("没有操作权限")
	}
	if err := h.access.AuthorizePlatformAdmin(c.Request.Context(), sess.UserID); err != nil {
		return nil, Actor{}, mapAccessError(err)
	}
	return sess, sessionActor(c, sess), nil
}

// resolveMerchant 解析当前会话用户生效的商户授权。
func (h *Handler) resolveMerchant(c *gin.Context, sess *httpapi.Session) (*user.MerchantAccess, *apperr.E) {
	if h.access == nil {
		return nil, apperr.Forbidden("没有操作权限")
	}
	ma, err := h.access.ResolveMerchantAccess(c.Request.Context(), sess.UserID)
	if err != nil {
		return nil, mapAccessError(err)
	}
	if ma == nil || ma.MerchantID == "" {
		return nil, apperr.Forbidden("没有操作权限")
	}
	return ma, nil
}

// resolveOps 解析当前会话用户的运营/代理授权范围。
func (h *Handler) resolveOps(c *gin.Context, sess *httpapi.Session) (*ops.Access, *apperr.E) {
	if h.ops == nil {
		return nil, apperr.Forbidden("没有操作权限")
	}
	ac, err := h.ops.ResolveAccess(c.Request.Context(), sess.UserID)
	if err != nil {
		return nil, mapAccessError(err)
	}
	if ac == nil {
		return nil, apperr.Forbidden("没有操作权限")
	}
	return ac, nil
}

func writeServiceError(c *gin.Context, err error) {
	if err == nil {
		return
	}
	if ae := apperr.From(err); ae != nil {
		httpapi.WriteError(c, ae)
		return
	}
	httpapi.WriteError(c, apperr.Internal(""))
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return strings.TrimSpace(*p)
}

func bodyRequiredString(b *httpapi.ObjectBody, key string) (string, *apperr.E) {
	v, present, appErr := b.Str(key)
	if appErr != nil {
		return "", appErr
	}
	if !present || v == nil || strings.TrimSpace(*v) == "" {
		return "", httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: key, Message: "不能为空"})
	}
	return strings.TrimSpace(*v), nil
}

func bodyRequiredInt(b *httpapi.ObjectBody, key string) (int, *apperr.E) {
	v, present, appErr := b.Float(key)
	if appErr != nil {
		return 0, appErr
	}
	if !present || v == nil {
		return 0, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: key, Message: "不能为空"})
	}
	if math.Trunc(*v) != *v {
		return 0, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: key, Message: "必须为整数"})
	}
	if *v > math.MaxInt32 || *v < math.MinInt32 {
		return 0, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: key, Message: "数值超出范围"})
	}
	return int(*v), nil
}

func bodyOptionalString(b *httpapi.ObjectBody, key string) (string, *apperr.E) {
	v, present, appErr := b.Str(key)
	if appErr != nil {
		return "", appErr
	}
	if !present || v == nil {
		return "", nil
	}
	return strings.TrimSpace(*v), nil
}

// ---- 商户端 ----

// GetMerchantBills 商户营业日账单（GET /v1/merchant/bills，from/to 为营业日闭区间）。
func (h *Handler) GetMerchantBills(c *gin.Context, params httpapi.GetMerchantBillsParams) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	ma, appErr := h.resolveMerchant(c, sess)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	filter := BillFilter{MerchantID: ma.MerchantID}
	if params.From != nil {
		filter.From = params.From.Time.Format("2006-01-02")
	}
	if params.To != nil {
		filter.To = params.To.Time.Format("2006-01-02")
	}
	if filter.From != "" && filter.To != "" && filter.From > filter.To {
		httpapi.WriteError(c, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: "from", Message: "开始日期不能晚于结束日期"}))
		return
	}
	rows, total, err := h.svc.ListBills(c.Request.Context(), filter, page.Offset(), page.Limit())
	if err != nil {
		writeServiceError(c, err)
		return
	}
	items := make([]httpapi.ServiceDayBill, 0, len(rows))
	for _, r := range rows {
		items = append(items, ToServiceDayBill(r))
	}
	c.JSON(http.StatusOK, httpapi.PageOfServiceDayBill{
		Items:    items,
		Page:     page.Page,
		PageSize: page.PageSize,
		Total:    int(total),
	})
}

// ---- 代理端 ----

// GetAgentRevenue 代理收益账本（GET /v1/agent/revenue，按代理主体与授权城市隔离）。
func (h *Handler) GetAgentRevenue(c *gin.Context, params httpapi.GetAgentRevenueParams) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	ac, appErr := h.resolveOps(c, sess)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if ac.AgentID == "" || !ac.IsCityAgent() {
		httpapi.WriteError(c, apperr.Forbidden("没有操作权限"))
		return
	}
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	filter := LedgerFilter{
		AgentID:        ac.AgentID,
		RestrictCities: !ac.PlatformAdmin,
		CityIDs:        ac.CityIDs,
	}
	rows, total, err := h.svc.ListLedger(c.Request.Context(), filter, page.Offset(), page.Limit())
	if err != nil {
		writeServiceError(c, err)
		return
	}
	items := make([]httpapi.AgentRevenueLedgerEntry, 0, len(rows))
	for _, r := range rows {
		items = append(items, ToAgentRevenueLedgerEntry(r))
	}
	c.JSON(http.StatusOK, httpapi.PageOfAgentRevenueLedgerEntry{
		Items:    items,
		Page:     page.Page,
		PageSize: page.PageSize,
		Total:    int(total),
	})
}

// PostAgentRevenueSettlementRequests 结算登记申请（POST /v1/agent/revenue/settlement-requests）。
// 请求体字段：city_id（必填，须在授权城市内）、merchant_id（必填，须属于该城市）、
// amount_fen（必填，非 0 整数）、note（可选，≤500 字符）。平台后续 confirm/settle。
func (h *Handler) PostAgentRevenueSettlementRequests(c *gin.Context) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	ac, appErr := h.resolveOps(c, sess)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if ac.AgentID == "" || !ac.IsCityAgent() {
		httpapi.WriteError(c, apperr.Forbidden("没有操作权限"))
		return
	}
	body, appErr := httpapi.BindObjectBody(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	cityID, appErr := bodyRequiredString(body, "city_id")
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	merchantID, appErr := bodyRequiredString(body, "merchant_id")
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	amountFen, appErr := bodyRequiredInt(body, "amount_fen")
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if amountFen == 0 {
		httpapi.WriteError(c, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: "amount_fen", Message: "不能为 0"}))
		return
	}
	note, appErr := bodyOptionalString(body, "note")
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if !ac.HasCity(cityID) {
		httpapi.WriteError(c, apperr.Forbidden("没有操作权限"))
		return
	}
	entry, err := h.svc.CreateSettlementRequest(c.Request.Context(), sessionActor(c, sess), SettlementRequestInput{
		AgentID:    ac.AgentID,
		CityID:     cityID,
		MerchantID: merchantID,
		AmountFen:  amountFen,
		Note:       note,
	})
	if err != nil {
		writeServiceError(c, err)
		return
	}
	c.JSON(http.StatusCreated, ToAgentRevenueLedgerEntry(*entry))
}

// ---- 平台后台：费率版本 ----

// GetAdminTariffs 费率版本列表（GET /v1/admin/tariffs）。
func (h *Handler) GetAdminTariffs(c *gin.Context) {
	if _, _, appErr := h.requireAdmin(c); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	rows, err := h.svc.ListTariffs(c.Request.Context())
	if err != nil {
		writeServiceError(c, err)
		return
	}
	out := make([]httpapi.TariffVersion, 0, len(rows))
	for _, r := range rows {
		out = append(out, ToTariffVersion(r))
	}
	c.JSON(http.StatusOK, out)
}

// PostAdminTariffs 新建费率版本（POST /v1/admin/tariffs）。
func (h *Handler) PostAdminTariffs(c *gin.Context) {
	_, actor, appErr := h.requireAdmin(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.TariffVersionRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	in := TariffInput{
		FeeType:   string(req.FeeType),
		AmountFen: req.AmountFen,
	}
	if req.RatioBp != nil {
		in.RatioBp = *req.RatioBp
	}
	if req.EffectiveFrom != nil {
		in.EffectiveFrom = req.EffectiveFrom
	}
	if req.Status != nil {
		in.Status = string(*req.Status)
	}
	t, err := h.svc.CreateTariff(c.Request.Context(), actor, in)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	c.JSON(http.StatusCreated, ToTariffVersion(*t))
}

// ---- 平台后台：账单 ----

// GetAdminBills 营业日账单列表（GET /v1/admin/bills）。
func (h *Handler) GetAdminBills(c *gin.Context, params httpapi.GetAdminBillsParams) {
	if _, _, appErr := h.requireAdmin(c); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	filter := BillFilter{
		MerchantID: derefStr(params.MerchantId),
		CityID:     derefStr(params.CityId),
	}
	if params.BusinessDay != nil {
		filter.BusinessDay = params.BusinessDay.Time.Format("2006-01-02")
	}
	rows, total, err := h.svc.ListBills(c.Request.Context(), filter, page.Offset(), page.Limit())
	if err != nil {
		writeServiceError(c, err)
		return
	}
	items := make([]httpapi.ServiceDayBill, 0, len(rows))
	for _, r := range rows {
		items = append(items, ToServiceDayBill(r))
	}
	c.JSON(http.StatusOK, httpapi.PageOfServiceDayBill{
		Items:    items,
		Page:     page.Page,
		PageSize: page.PageSize,
		Total:    int(total),
	})
}

// PostAdminBillConfirm 确认账单（POST /v1/admin/bills/{id}/confirm）。
func (h *Handler) PostAdminBillConfirm(c *gin.Context, id string) {
	_, actor, appErr := h.requireAdmin(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	b, err := h.svc.ConfirmBill(c.Request.Context(), actor, id)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	c.JSON(http.StatusOK, ToServiceDayBill(*b))
}

// PostAdminBillMarkPaid 标记已支付（POST /v1/admin/bills/{id}/mark-paid）。
// 请求体为 JSON 对象（可为 {}）；支付成功后按开关记提代理收益。
func (h *Handler) PostAdminBillMarkPaid(c *gin.Context, id string) {
	_, actor, appErr := h.requireAdmin(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if _, appErr := httpapi.BindObjectBody(c); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	b, err := h.svc.MarkBillPaid(c.Request.Context(), actor, id)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	c.JSON(http.StatusOK, ToServiceDayBill(*b))
}

// PostAdminBillWaive 豁免账单（POST /v1/admin/bills/{id}/waive）。
func (h *Handler) PostAdminBillWaive(c *gin.Context, id string) {
	_, actor, appErr := h.requireAdmin(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.ReasonRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	b, err := h.svc.WaiveBill(c.Request.Context(), actor, id, req.Reason)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	c.JSON(http.StatusOK, ToServiceDayBill(*b))
}

// PostAdminBillAdjust 账单调整（POST /v1/admin/bills/{id}/adjust）。
func (h *Handler) PostAdminBillAdjust(c *gin.Context, id string) {
	_, actor, appErr := h.requireAdmin(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.BillAdjustRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	b, err := h.svc.AdjustBill(c.Request.Context(), actor, id, req.AdjustmentFen, req.Reason)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	c.JSON(http.StatusOK, ToServiceDayBill(*b))
}

// ---- 平台后台：代理收益账本 ----

// GetAdminAgentLedger 代理收益账本列表（GET /v1/admin/agent-ledger）。
func (h *Handler) GetAdminAgentLedger(c *gin.Context, params httpapi.GetAdminAgentLedgerParams) {
	if _, _, appErr := h.requireAdmin(c); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	filter := LedgerFilter{AgentID: derefStr(params.AgentId)}
	if params.Status != nil && strings.TrimSpace(*params.Status) != "" {
		status, ok := LedgerStatusFromAPI(strings.TrimSpace(*params.Status))
		if !ok {
			httpapi.WriteError(c, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: "status", Message: "状态仅支持 pending/confirmed/settled/void"}))
			return
		}
		filter.Status = status
	}
	rows, total, err := h.svc.ListLedger(c.Request.Context(), filter, page.Offset(), page.Limit())
	if err != nil {
		writeServiceError(c, err)
		return
	}
	items := make([]httpapi.AgentRevenueLedgerEntry, 0, len(rows))
	for _, r := range rows {
		items = append(items, ToAgentRevenueLedgerEntry(r))
	}
	c.JSON(http.StatusOK, httpapi.PageOfAgentRevenueLedgerEntry{
		Items:    items,
		Page:     page.Page,
		PageSize: page.PageSize,
		Total:    int(total),
	})
}

// PostAdminAgentLedgerConfirm 确认收益条目（POST /v1/admin/agent-ledger/{id}/confirm）。
func (h *Handler) PostAdminAgentLedgerConfirm(c *gin.Context, id string) {
	_, actor, appErr := h.requireAdmin(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	l, err := h.svc.ConfirmLedgerEntry(c.Request.Context(), actor, id)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	c.JSON(http.StatusOK, ToAgentRevenueLedgerEntry(*l))
}

// PostAdminAgentLedgerSettle 标记收益已结算（POST /v1/admin/agent-ledger/{id}/settle）。
func (h *Handler) PostAdminAgentLedgerSettle(c *gin.Context, id string) {
	_, actor, appErr := h.requireAdmin(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if _, appErr := httpapi.BindObjectBody(c); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	l, err := h.svc.SettleLedgerEntry(c.Request.Context(), actor, id)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	c.JSON(http.StatusOK, ToAgentRevenueLedgerEntry(*l))
}
