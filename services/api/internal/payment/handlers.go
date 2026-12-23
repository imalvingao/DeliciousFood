package payment

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/user"
)

// AccessResolver 解析当前会话用户的平台/商户授权（由 *user.Service 实现）。
type AccessResolver interface {
	AuthorizePlatformAdmin(ctx context.Context, userID string) error
	ResolveMerchantAccess(ctx context.Context, userID string) (*user.MerchantAccess, error)
}

// Handler 是预订/支付/退款/核销/对账 HTTP 处理器集合。
type Handler struct {
	svc         *Service
	access      AccessResolver
	landingBase string
}

// NewHandler 构造 payment HTTP 处理器；landingBase 为核销确认页落地地址前缀（可选）。
func NewHandler(svc *Service, access AccessResolver, landingBase ...string) *Handler {
	base := ""
	if len(landingBase) > 0 {
		base = strings.TrimRight(strings.TrimSpace(landingBase[0]), "/")
	}
	return &Handler{svc: svc, access: access, landingBase: base}
}

// qrPayload 生成二维码内容：配置落地基址时编码 HTTPS 核销确认页地址（保留 token 签名与 TTL 机制不变），
// 未配置时保留历史 dfredeem:// 占位协议（微信扫一扫不可直接打开，需配置正式域名/HTTPS）。
func (h *Handler) qrPayload(token string) string {
	if h.landingBase == "" {
		return "dfredeem://" + token
	}
	return h.landingBase + "/pages/merchant/redeem-confirm/index?code=" + url.QueryEscape(token)
}

func requireSession(c *gin.Context) (*httpapi.Session, *apperr.E) {
	sess, ok := httpapi.SessionFrom(c)
	if !ok || sess == nil || sess.UserID == "" {
		return nil, apperr.Unauthenticated("缺少认证令牌")
	}
	return sess, nil
}

func (h *Handler) resolveAccess(c *gin.Context) (Access, *httpapi.Session, *apperr.E) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		return Access{}, nil, appErr
	}
	ctx := c.Request.Context()
	a := Access{
		UserID:    sess.UserID,
		RequestID: httpapi.RequestIDFrom(c),
		IP:        c.ClientIP(),
	}
	if len(sess.Roles) > 0 {
		a.Role = sess.Roles[0]
	}
	if h.access != nil {
		if err := h.access.AuthorizePlatformAdmin(ctx, sess.UserID); err == nil {
			a.IsAdmin = true
			a.Role = user.RolePlatformAdmin
		}
		if ma, err := h.access.ResolveMerchantAccess(ctx, sess.UserID); err == nil && ma != nil && ma.MerchantID != "" {
			a.MerchantID = ma.MerchantID
			a.IsMerchantOwner = ma.IsOwner()
			a.IsMerchantStaff = !ma.IsOwner() && ma.Role == user.RoleMerchantStaff
			a.CanRedeem = ma.IsOwner() || hasPermission(ma.Permissions, user.PermTradeRedeem)
			if a.Role == "" {
				a.Role = ma.Role
			}
		} else if err != nil {
			if ae := apperr.From(err); ae != nil && ae.Code == apperr.CodeUnauthenticated {
				return Access{}, nil, ae
			}
		}
	}
	return a, sess, nil
}

func hasPermission(perms []string, want string) bool {
	for _, p := range perms {
		if p == want || p == "*" {
			return true
		}
	}
	return false
}

func readOptionalJSONBody(c *gin.Context) ([]byte, bool, *apperr.E) {
	if c.Request == nil || c.Request.Body == nil {
		return nil, false, nil
	}
	raw, err := io.ReadAll(c.Request.Body)
	if err != nil {
		return nil, false, apperr.Validation("请求体读取失败")
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, false, nil
	}
	return raw, true, nil
}

func bindOptionalBody(c *gin.Context, dst any) (bool, *apperr.E) {
	raw, present, appErr := readOptionalJSONBody(c)
	if appErr != nil {
		return false, appErr
	}
	if !present {
		return false, nil
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(raw))
	if appErr := httpapi.BindJSON(c, dst); appErr != nil {
		return false, appErr
	}
	return true, nil
}

// PostBookings 创建预订（POST /v1/bookings）。
func (h *Handler) PostBookings(c *gin.Context, params httpapi.PostBookingsParams) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.CreateBookingRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	key := strings.TrimSpace(httpapi.IdempotencyKeyFrom(c))
	if key == "" && params.IdempotencyKey != nil {
		key = strings.TrimSpace(*params.IdempotencyKey)
	}
	if key == "" && req.IdempotencyKey != nil {
		key = strings.TrimSpace(*req.IdempotencyKey)
	}
	items := make([]CreateBookingItemInput, 0, len(req.Items))
	for _, it := range req.Items {
		items = append(items, CreateBookingItemInput{SessionMenuItemID: it.SessionMenuItemId, Qty: it.Qty})
	}
	in := CreateBookingInput{
		SessionID:      req.SessionId,
		SlotID:         req.SlotId,
		Items:          items,
		PartySize:      req.PartySize,
		ContactName:    req.ContactName,
		ContactPhone:   req.ContactPhone,
		Remark:         req.Remark,
		IdempotencyKey: key,
		TrialNoPayment: httpapi.TrialNoPaymentFrom(c),
	}
	res, err := h.svc.CreateBooking(c.Request.Context(), sess.UserID, in)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	c.JSON(http.StatusCreated, CreateBookingResponseDTO(res))
}

// GetBookings 我的预订列表（GET /v1/bookings）。
func (h *Handler) GetBookings(c *gin.Context, params httpapi.GetBookingsParams) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	rows, total, err := h.svc.ListCustomerBookings(c.Request.Context(), sess.UserID, params.Status, params.From, params.To, page.Offset(), page.PageSize)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	items := make([]httpapi.Booking, 0, len(rows))
	for _, b := range rows {
		bitems, err := h.svc.BookingItems(c.Request.Context(), b.ID)
		if err != nil {
			httpapi.WriteError(c, err)
			return
		}
		items = append(items, BookingDTO(b, bitems))
	}
	c.JSON(http.StatusOK, httpapi.PageOfBooking{Items: items, Page: page.Page, PageSize: page.PageSize, Total: int(total)})
}

// GetBooking 订单详情（GET /v1/bookings/{id}）。
func (h *Handler) GetBooking(c *gin.Context, id string) {
	access, _, appErr := h.resolveAccess(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	view, err := h.svc.GetBookingView(c.Request.Context(), access, id)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, BookingDetailDTO(*view))
}

// PostBookingRedeem 商户按订单 ID 核销（POST /v1/bookings/{id}/redeem）。
func (h *Handler) PostBookingRedeem(c *gin.Context, id string) {
	access, _, appErr := h.resolveAccess(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.RedeemBookingRequest
	if _, appErr := bindOptionalBody(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	code := ""
	if req.Code != nil {
		code = *req.Code
	}
	res, err := h.svc.RedeemBookingByID(c.Request.Context(), access, id, code)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, RedeemBookingResponseDTO(res))
}

// PostBookingRedeemToken 生成核销凭证（POST /v1/bookings/{id}/redeem-token）。
func (h *Handler) PostBookingRedeemToken(c *gin.Context, id string) {
	access, _, appErr := h.resolveAccess(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	token, exp, err := h.svc.GenerateRedeemToken(c.Request.Context(), access, id)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	qr := h.qrPayload(token)
	c.JSON(http.StatusOK, httpapi.RedeemTokenResponse{RedeemToken: token, ExpiresAt: exp, QrPayload: &qr})
}

// PostBookingCancel 取消订单（POST /v1/bookings/{id}/cancel）。
func (h *Handler) PostBookingCancel(c *gin.Context, id string) {
	access, _, appErr := h.resolveAccess(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.CancelBookingRequest
	if _, appErr := bindOptionalBody(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	reason := ""
	if req.Reason != nil {
		reason = *req.Reason
	}
	res, err := h.svc.CancelBooking(c.Request.Context(), access, id, reason)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	out := httpapi.CancelBookingResponse{
		Booking: BookingDTO(res.Booking.Booking, res.Booking.Items),
		Refund:  nullableNull[httpapi.Refund](),
	}
	if res.Refund != nil {
		out.Refund = nullableWithValue(RefundDTO(*res.Refund))
	}
	c.JSON(http.StatusOK, out)
}

// PostPaymentCallback 支付渠道回调（POST /v1/payments/callback/{provider}，公开+验签）。
func (h *Handler) PostPaymentCallback(c *gin.Context, provider string) {
	raw, err := io.ReadAll(c.Request.Body)
	if err != nil {
		httpapi.WriteError(c, apperr.Validation("请求体读取失败"))
		return
	}
	if _, err := h.svc.ProcessPaymentCallback(c.Request.Context(), provider, raw, c.Request.Header); err != nil {
		httpapi.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, httpapi.ProviderCallbackResponse{Code: httpapi.SUCCESS, Message: "成功"})
}

// PostRefundCallback 退款渠道回调（POST /v1/refunds/callback/{provider}，公开+验签）。
func (h *Handler) PostRefundCallback(c *gin.Context, provider string) {
	raw, err := io.ReadAll(c.Request.Body)
	if err != nil {
		httpapi.WriteError(c, apperr.Validation("请求体读取失败"))
		return
	}
	if _, err := h.svc.ProcessRefundCallback(c.Request.Context(), provider, raw, c.Request.Header); err != nil {
		httpapi.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, httpapi.ProviderCallbackResponse{Code: httpapi.SUCCESS, Message: "成功"})
}

// PostPaymentMockConfirm 模拟支付成功回调（POST /v1/payments/{id}/mock-confirm）。
func (h *Handler) PostPaymentMockConfirm(c *gin.Context, id string) {
	access, _, appErr := h.resolveAccess(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	pay, err := h.svc.MockConfirmPayment(c.Request.Context(), access, id)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, PaymentDTO(*pay, false))
}

// GetPayment 支付单详情（GET /v1/payments/{id}）。
func (h *Handler) GetPayment(c *gin.Context, id string) {
	access, _, appErr := h.resolveAccess(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	pay, err := h.svc.GetPayment(c.Request.Context(), access, id)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, PaymentDTO(*pay, false))
}

// GetMerchantOrders 商户订单列表（GET /v1/merchant/orders）。
func (h *Handler) GetMerchantOrders(c *gin.Context, params httpapi.GetMerchantOrdersParams) {
	access, _, appErr := h.resolveAccess(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if access.MerchantID == "" || !access.merchantRole() {
		httpapi.WriteError(c, apperr.Forbidden("没有操作权限"))
		return
	}
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	rows, total, err := h.svc.ListMerchantOrders(c.Request.Context(), access, params.SessionId, params.Status, params.SlotId, page.Offset(), page.PageSize)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	items := make([]httpapi.Booking, 0, len(rows))
	for _, b := range rows {
		bitems, err := h.svc.BookingItems(c.Request.Context(), b.ID)
		if err != nil {
			httpapi.WriteError(c, err)
			return
		}
		items = append(items, BookingDTO(b, bitems))
	}
	c.JSON(http.StatusOK, httpapi.PageOfBooking{Items: items, Page: page.Page, PageSize: page.PageSize, Total: int(total)})
}

// PostMerchantOrderConfirm 商户确认订单（POST /v1/merchant/orders/{id}/confirm）。
func (h *Handler) PostMerchantOrderConfirm(c *gin.Context, id string) {
	access, _, appErr := h.resolveAccess(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	view, err := h.svc.ConfirmMerchantOrder(c.Request.Context(), access, id)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, BookingDTO(view.Booking, view.Items))
}

// GetMerchantRedemptionLookup 核销查询（GET /v1/merchant/redemptions/lookup）。
func (h *Handler) GetMerchantRedemptionLookup(c *gin.Context, params httpapi.GetMerchantRedemptionLookupParams) {
	access, _, appErr := h.resolveAccess(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	res, err := h.svc.MerchantLookup(c.Request.Context(), access, params.Code)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, RedemptionLookupResponseDTO(res))
}

// PostMerchantRedemptions 商户核销（POST /v1/merchant/redemptions）。
func (h *Handler) PostMerchantRedemptions(c *gin.Context) {
	access, _, appErr := h.resolveAccess(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.MerchantRedeemRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	bookingNo := ""
	if req.BookingNo != nil {
		bookingNo = *req.BookingNo
	}
	token := ""
	if req.RedeemToken != nil {
		token = *req.RedeemToken
	}
	res, err := h.svc.MerchantRedeemWithConfirm(c.Request.Context(), access, bookingNo, token, req.ConfirmOrder != nil && *req.ConfirmOrder)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, RedeemBookingResponseDTO(res))
}

// GetAdminReconcileCases 对账异常工单列表（GET /v1/admin/reconcile-cases）。
func (h *Handler) GetAdminReconcileCases(c *gin.Context, params httpapi.GetAdminReconcileCasesParams) {
	access, _, appErr := h.resolveAccess(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	rows, total, err := h.svc.ListReconcileCases(c.Request.Context(), access, params.Status, page.Offset(), page.PageSize)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	items := make([]httpapi.ReconcileCase, 0, len(rows))
	for _, rc := range rows {
		items = append(items, ReconcileCaseDTO(rc))
	}
	c.JSON(http.StatusOK, httpapi.PageOfReconcileCase{Items: items, Page: page.Page, PageSize: page.PageSize, Total: int(total)})
}

// PostAdminReconcileCaseResolve 处理对账异常工单（POST /v1/admin/reconcile-cases/{id}/resolve）。
func (h *Handler) PostAdminReconcileCaseResolve(c *gin.Context, id string) {
	access, _, appErr := h.resolveAccess(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	raw, present, appErr := readOptionalJSONBody(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	status := ""
	resolution := ""
	if present {
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil {
			httpapi.WriteError(c, apperr.Validation("请求体不是合法的 JSON 对象"))
			return
		}
		if v, ok := body["status"].(string); ok {
			status = v
		}
		if v, ok := body["resolution"].(string); ok {
			resolution = v
		}
		if resolution == "" {
			if v, ok := body["conclusion"].(string); ok {
				resolution = v
			}
		}
	}
	rc, err := h.svc.ResolveReconcileCase(c.Request.Context(), access, id, status, resolution)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, ReconcileCaseDTO(*rc))
}

// GetAdminBookings 平台订单列表（GET /v1/admin/bookings）。
func (h *Handler) GetAdminBookings(c *gin.Context, params httpapi.GetAdminBookingsParams) {
	access, _, appErr := h.resolveAccess(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	if !access.IsAdmin {
		httpapi.WriteError(c, apperr.Forbidden("仅平台管理员可操作"))
		return
	}
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	rows, total, err := h.svc.ListAdminBookings(c.Request.Context(), params.MerchantId, params.Status, page.Offset(), page.PageSize)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	items := make([]httpapi.Booking, 0, len(rows))
	for _, b := range rows {
		bitems, err := h.svc.BookingItems(c.Request.Context(), b.ID)
		if err != nil {
			httpapi.WriteError(c, err)
			return
		}
		items = append(items, BookingDTO(b, bitems))
	}
	c.JSON(http.StatusOK, httpapi.PageOfBooking{Items: items, Page: page.Page, PageSize: page.PageSize, Total: int(total)})
}

// PostAdminBookingRefund 平台管理员退款（POST /v1/admin/bookings/{id}/refund）。
func (h *Handler) PostAdminBookingRefund(c *gin.Context, id string, params httpapi.PostAdminBookingRefundParams) {
	access, _, appErr := h.resolveAccess(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.RefundBookingRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	key := strings.TrimSpace(httpapi.IdempotencyKeyFrom(c))
	if key == "" && params.IdempotencyKey != nil {
		key = strings.TrimSpace(*params.IdempotencyKey)
	}
	if key == "" && req.IdempotencyKey != nil {
		key = strings.TrimSpace(*req.IdempotencyKey)
	}
	amount := 0
	amountProvided := req.AmountFen != nil
	if amountProvided {
		amount = *req.AmountFen
	}
	reason := ""
	if req.Reason != nil {
		reason = *req.Reason
	}
	refund, booking, err := h.svc.AdminRefund(c.Request.Context(), access, id, amount, amountProvided, reason, key)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, httpapi.RefundBookingResponse{
		Refund:  RefundDTO(*refund),
		Booking: BookingDTO(*booking, nil),
	})
}

// GetAdminOutboxTasks outbox 任务列表（GET /v1/admin/outbox-tasks）。
func (h *Handler) GetAdminOutboxTasks(c *gin.Context, params httpapi.GetAdminOutboxTasksParams) {
	access, _, appErr := h.resolveAccess(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	rows, total, err := h.svc.ListOutboxTasks(c.Request.Context(), access, params.Status, page.Offset(), page.PageSize)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	items := make([]httpapi.OutboxTask, 0, len(rows))
	for _, t := range rows {
		items = append(items, OutboxTaskDTO(t))
	}
	c.JSON(http.StatusOK, httpapi.PageOfOutboxTask{Items: items, Page: page.Page, PageSize: page.PageSize, Total: int(total)})
}
