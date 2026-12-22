package trade

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"time"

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

// Handler 是 trade 模块的 HTTP 处理器集合（由 internal/app 组合到 ServerInterface）。
// 授权判定一律以会话 user_id + DB role_grant 为权威；归属字段仅来自路由参数与授权解析。
type Handler struct {
	svc    Service
	access AccessResolver
}

// NewHandler 构造 trade HTTP 处理器。
func NewHandler(svc Service, access AccessResolver) *Handler {
	return &Handler{svc: svc, access: access}
}

func requireSession(c *gin.Context) (*httpapi.Session, *apperr.E) {
	sess, ok := httpapi.SessionFrom(c)
	if !ok || sess == nil || sess.UserID == "" {
		return nil, apperr.Unauthenticated("缺少认证令牌")
	}
	return sess, nil
}

// requireMerchantAccess 校验会话并解析当前用户的商户访问授权（无会话 401；无授权 403）。
func (h *Handler) requireMerchantAccess(c *gin.Context) (*httpapi.Session, *user.MerchantAccess, *apperr.E) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		return nil, nil, appErr
	}
	if h.access == nil {
		return nil, nil, apperr.Forbidden("没有操作权限")
	}
	access, err := h.access.ResolveMerchantAccess(c.Request.Context(), sess.UserID)
	if err != nil {
		return nil, nil, apperr.From(err)
	}
	if access == nil || access.MerchantID == "" {
		return nil, nil, apperr.Forbidden("没有操作权限")
	}
	return sess, access, nil
}

// actorFrom 由会话与角色构造审计主体（角色仅作审计记录，授权判定始终查库）。
func actorFrom(c *gin.Context, sess *httpapi.Session, role string) Actor {
	if role == "" {
		if sess != nil && len(sess.Roles) > 0 {
			role = sess.Roles[0]
		} else {
			role = user.RoleCustomer
		}
	}
	id := ""
	if sess != nil {
		id = sess.UserID
	}
	return Actor{
		ID:        id,
		Role:      role,
		RequestID: httpapi.RequestIDFrom(c),
		IP:        c.ClientIP(),
	}
}

func toPage(p httpapi.Page) Page {
	return Page{Page: p.Page, PageSize: p.PageSize}
}

func writeJSON(c *gin.Context, status int, body any) {
	c.JSON(status, body)
}

func writePage[T any](c *gin.Context, items []T, p httpapi.Page, total int64) {
	writeJSON(c, http.StatusOK, httpapi.PageResponse[T]{
		Items:    items,
		Page:     p.Page,
		PageSize: p.PageSize,
		Total:    int(total),
	})
}

// readOptionalJSONBody 读取请求体；空体（或仅空白）返回 nil,false,nil，非空返回原始字节。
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

// optionalObjectBody 解析可选 JSON 对象请求体：空体返回 nil 对象；非对象或非法 JSON 返回 400。
func optionalObjectBody(c *gin.Context) (*httpapi.ObjectBody, *apperr.E) {
	raw, present, appErr := readOptionalJSONBody(c)
	if appErr != nil {
		return nil, appErr
	}
	if !present {
		return nil, nil
	}
	// 复用 httpapi.BindJSON 的语义：重新构造请求体后调用 BindObjectBody。
	c.Request.Body = io.NopCloser(bytes.NewReader(raw))
	return httpapi.BindObjectBody(c)
}

// ---- 菜品库 ----

// GetMerchantDishes 菜品库分页列表（GET /v1/merchant/dishes）。
func (h *Handler) GetMerchantDishes(c *gin.Context, params httpapi.GetMerchantDishesParams) {
	sess, access, appErr := h.requireMerchantAccess(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	rows, total, err := h.svc.ListDishes(c.Request.Context(), actorFrom(c, sess, access.Role), access.MerchantID, toPage(page))
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writePage(c, DishListDTO(rows), page, total)
}

func dishInputFromRequest(req httpapi.DishUpsertRequest) DishInput {
	in := DishInput{
		Name:        req.Name,
		Description: req.Description,
		ImageURL:    req.ImageUrl,
		PriceFen:    req.PriceFen,
	}
	if req.Status != nil {
		v := string(*req.Status)
		in.Status = &v
	}
	return in
}

// PostMerchantDishes 创建菜品（POST /v1/merchant/dishes）。
func (h *Handler) PostMerchantDishes(c *gin.Context) {
	sess, access, appErr := h.requireMerchantAccess(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.DishUpsertRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	d, err := h.svc.CreateDish(c.Request.Context(), actorFrom(c, sess, access.Role), access.MerchantID, dishInputFromRequest(req))
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusCreated, DishDTO(*d))
}

// PatchMerchantDish 更新菜品（PATCH /v1/merchant/dishes/{id}）。
func (h *Handler) PatchMerchantDish(c *gin.Context, id string) {
	sess, access, appErr := h.requireMerchantAccess(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.DishUpsertRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	d, err := h.svc.UpdateDish(c.Request.Context(), actorFrom(c, sess, access.Role), access.MerchantID, id, dishInputFromRequest(req))
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, DishDTO(*d))
}

// ---- 营业场次 ----

// GetMerchantSessions 场次分页列表（GET /v1/merchant/sessions）。
func (h *Handler) GetMerchantSessions(c *gin.Context, params httpapi.GetMerchantSessionsParams) {
	sess, access, appErr := h.requireMerchantAccess(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	filter := SessionListFilter{Status: params.Status, From: params.From, To: params.To}
	rows, total, err := h.svc.ListSessions(c.Request.Context(), actorFrom(c, sess, access.Role), access.MerchantID, filter, toPage(page))
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writePage(c, BusinessSessionListDTO(rows), page, total)
}

func sessionInputFromRequest(req httpapi.SessionUpsertRequest) SessionInput {
	in := SessionInput{
		Day:     req.Day.Time,
		Title:   req.Title,
		Address: req.Address,
		Note:    req.Note,
		StartAt: req.StartAt,
		EndAt:   req.EndAt,
		Lat:     req.Lat,
		Lng:     req.Lng,
	}
	if req.Items != nil {
		in.HasItems = true
		in.Items = make([]SessionItemInput, 0, len(*req.Items))
		for _, it := range *req.Items {
			in.Items = append(in.Items, SessionItemInput{DishID: it.DishId, PriceFen: it.PriceFen, TotalQty: it.TotalQty})
		}
	}
	if req.Slots != nil {
		in.HasSlots = true
		in.Slots = make([]SessionSlotInput, 0, len(*req.Slots))
		for _, sl := range *req.Slots {
			in.Slots = append(in.Slots, SessionSlotInput{StartAt: sl.StartAt, EndAt: sl.EndAt, Capacity: sl.Capacity})
		}
	}
	return in
}

// PostMerchantSessions 创建草稿场次（POST /v1/merchant/sessions）。
func (h *Handler) PostMerchantSessions(c *gin.Context) {
	sess, access, appErr := h.requireMerchantAccess(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.SessionUpsertRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	v, err := h.svc.CreateSession(c.Request.Context(), actorFrom(c, sess, access.Role), access.MerchantID, sessionInputFromRequest(req))
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusCreated, BusinessSessionDTO(v.Session, v.Items, v.Slots))
}

// parseOptionalDay 解析 YYYY-MM-DD 日期字符串（返回 UTC 零点）。
func parseOptionalDay(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return time.Time{}, false
	}
	return t.UTC(), true
}

// PostMerchantSessionsCopy 复制上一已发布场次为新草稿（POST /v1/merchant/sessions/copy）。
// 请求体可选：{day?: "YYYY-MM-DD", start_at?: RFC3339, end_at?: RFC3339}。
func (h *Handler) PostMerchantSessionsCopy(c *gin.Context) {
	sess, access, appErr := h.requireMerchantAccess(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	body, appErr := optionalObjectBody(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	in := CopySessionInput{}
	if body != nil {
		if dayStr, present, e := body.Str("day"); e != nil {
			httpapi.WriteError(c, e)
			return
		} else if present && dayStr != nil && strings.TrimSpace(*dayStr) != "" {
			day, ok := parseOptionalDay(*dayStr)
			if !ok {
				httpapi.WriteError(c, httpapi.ValidationFailed("复制场次参数校验失败", httpapi.FieldError{Field: "day", Message: "日期格式需为 YYYY-MM-DD"}))
				return
			}
			in.Day = &day
		}
		if t, present, e := body.Time("start_at"); e != nil {
			httpapi.WriteError(c, e)
			return
		} else if present && t != nil {
			in.StartAt = t
		}
		if t, present, e := body.Time("end_at"); e != nil {
			httpapi.WriteError(c, e)
			return
		} else if present && t != nil {
			in.EndAt = t
		}
	}
	v, err := h.svc.CopySession(c.Request.Context(), actorFrom(c, sess, access.Role), access.MerchantID, in)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusCreated, BusinessSessionDTO(v.Session, v.Items, v.Slots))
}

// GetMerchantSession 场次详情（GET /v1/merchant/sessions/{id}）。
func (h *Handler) GetMerchantSession(c *gin.Context, id string) {
	sess, access, appErr := h.requireMerchantAccess(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	v, err := h.svc.GetSessionDetail(c.Request.Context(), actorFrom(c, sess, access.Role), access.MerchantID, id)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, BusinessSessionDetailDTO(v.Session, v.Items, v.Slots, v.Summary))
}

// PatchMerchantSession 编辑草稿场次（PATCH /v1/merchant/sessions/{id}）。
func (h *Handler) PatchMerchantSession(c *gin.Context, id string) {
	sess, access, appErr := h.requireMerchantAccess(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.SessionUpsertRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	v, err := h.svc.UpdateSession(c.Request.Context(), actorFrom(c, sess, access.Role), access.MerchantID, id, sessionInputFromRequest(req))
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, BusinessSessionDTO(v.Session, v.Items, v.Slots))
}

// PostMerchantSessionCancel 取消营业场次（POST /v1/merchant/sessions/{id}/cancel）。
// 请求体可选：{reason?}。
func (h *Handler) PostMerchantSessionCancel(c *gin.Context, id string) {
	sess, access, appErr := h.requireMerchantAccess(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	body, appErr := optionalObjectBody(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	reason := ""
	if body != nil {
		if v, present, e := body.Str("reason"); e != nil {
			httpapi.WriteError(c, e)
			return
		} else if present && v != nil {
			reason = *v
		}
	}
	v, err := h.svc.CancelSession(c.Request.Context(), actorFrom(c, sess, access.Role), access.MerchantID, id, reason)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, BusinessSessionDTO(v.Session, v.Items, v.Slots))
}

// PatchMerchantSessionLocation 场次地点变更（PATCH /v1/merchant/sessions/{id}/location）。
func (h *Handler) PatchMerchantSessionLocation(c *gin.Context, id string) {
	sess, access, appErr := h.requireMerchantAccess(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.SessionLocationRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	in := LocationInput{Address: req.Address, Lat: req.Lat, Lng: req.Lng, Reason: req.Reason}
	v, err := h.svc.ChangeSessionLocation(c.Request.Context(), actorFrom(c, sess, access.Role), access.MerchantID, id, in)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, BusinessSessionDTO(v.Session, v.Items, v.Slots))
}

// PostMerchantSessionPublish 发布场次（POST /v1/merchant/sessions/{id}/publish）。
func (h *Handler) PostMerchantSessionPublish(c *gin.Context, id string) {
	sess, access, appErr := h.requireMerchantAccess(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	v, err := h.svc.PublishSession(c.Request.Context(), actorFrom(c, sess, access.Role), access.MerchantID, id)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, BusinessSessionDTO(v.Session, v.Items, v.Slots))
}

// GetMerchantSessionPrepSummary 备菜汇总（GET /v1/merchant/sessions/{id}/prep-summary）。
func (h *Handler) GetMerchantSessionPrepSummary(c *gin.Context, id string) {
	sess, access, appErr := h.requireMerchantAccess(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	v, err := h.svc.GetPrepSummary(c.Request.Context(), actorFrom(c, sess, access.Role), access.MerchantID, id)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, PrepSummaryDTO(v.SessionID, v.Items, v.ItemSold, v.Slots, v.SlotSummary, v.GeneratedAt))
}

// ---- 菜单项与时段 ----

// PatchMerchantSessionMenuItem 更新场次菜单项（售罄/价格/库存/状态）（PATCH /v1/merchant/session-menu-items/{id}）。
func (h *Handler) PatchMerchantSessionMenuItem(c *gin.Context, id string) {
	sess, access, appErr := h.requireMerchantAccess(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	var req httpapi.SessionMenuItemUpdateRequest
	if appErr := httpapi.BindJSON(c, &req); appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	patch := MenuItemPatch{IsSoldOut: req.IsSoldOut, PriceFen: req.PriceFen, TotalQty: req.TotalQty}
	if req.Status != nil {
		v := string(*req.Status)
		patch.Status = &v
	}
	it, err := h.svc.UpdateSessionMenuItem(c.Request.Context(), actorFrom(c, sess, access.Role), access.MerchantID, id, patch)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, SessionMenuItemDTO(*it))
}

// GetMerchantTimeSlots 商户时段列表（GET /v1/merchant/time-slots?session_id=）。
func (h *Handler) GetMerchantTimeSlots(c *gin.Context, params httpapi.GetMerchantTimeSlotsParams) {
	sess, access, appErr := h.requireMerchantAccess(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	rows, err := h.svc.ListTimeSlots(c.Request.Context(), actorFrom(c, sess, access.Role), access.MerchantID, params.SessionId)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, TimeSlotListDTO(rows))
}

// PatchMerchantTimeSlots 批量更新时段容量/状态（PATCH /v1/merchant/time-slots）。
// 请求体支持 [{id, capacity?, status?}] 或 {items:[...]} / {slots:[...]}。
func (h *Handler) PatchMerchantTimeSlots(c *gin.Context) {
	sess, access, appErr := h.requireMerchantAccess(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	raw, _, appErr := readOptionalJSONBody(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	patches, appErr := parseTimeSlotPatches(raw)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	rows, err := h.svc.UpdateTimeSlots(c.Request.Context(), actorFrom(c, sess, access.Role), access.MerchantID, patches)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, TimeSlotListDTO(rows))
}

// ---- 公开查询 ----

// GetMerchantToday 商户今日主页（公开）：当前营业场次、下一场次与规则快照。
func (h *Handler) GetMerchantToday(c *gin.Context, id string) {
	v, err := h.svc.GetMerchantToday(c.Request.Context(), id)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, MerchantTodayDTO(v.Merchant, v.Session, v.Items, v.Slots, v.Next, v.Rule))
}

// GetPublicMerchantSessions 商户公开场次列表（GET /v1/merchants/{id}/sessions）。
func (h *Handler) GetPublicMerchantSessions(c *gin.Context, id string, params httpapi.GetPublicMerchantSessionsParams) {
	page, appErr := httpapi.NewPage(params.Page, params.PageSize)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	rows, total, err := h.svc.ListPublicSessions(c.Request.Context(), id, params.From, params.To, toPage(page))
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writePage(c, BusinessSessionListDTO(rows), page, total)
}

// GetPublicMerchantSession 商户公开场次详情（GET /v1/merchants/{id}/sessions/{sid}）。
func (h *Handler) GetPublicMerchantSession(c *gin.Context, id string, sid string) {
	v, err := h.svc.GetPublicSession(c.Request.Context(), id, sid)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, BusinessSessionDTO(v.Session, v.Items, v.Slots))
}

// ---- 订单变更确认与退款触发 ----

// PostBookingAcknowledgeChange 顾客确认已阅读订单地点变更通知（POST /v1/bookings/{id}/acknowledge-change）。
func (h *Handler) PostBookingAcknowledgeChange(c *gin.Context, id string) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	v, err := h.svc.AcknowledgeBookingChange(c.Request.Context(), actorFrom(c, sess, ""), id)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, BookingDTO(v.Booking, v.Items))
}

// PostBookingRefund 触发订单退款（POST /v1/bookings/{id}/refund）。
// 允许：平台管理员、订单所属顾客本人、订单所属商户 owner。退款执行由 T10 处理。
// 幂等键优先级：Idempotency-Key header > query/params > 请求体 idempotency_key。
func (h *Handler) PostBookingRefund(c *gin.Context, id string, params httpapi.PostBookingRefundParams) {
	sess, appErr := requireSession(c)
	if appErr != nil {
		httpapi.WriteError(c, appErr)
		return
	}
	ctx := c.Request.Context()
	isAdmin := false
	var access *RefundAccess
	if h.access != nil {
		if err := h.access.AuthorizePlatformAdmin(ctx, sess.UserID); err == nil {
			isAdmin = true
		} else {
			ae := apperr.From(err)
			if ae.Code == apperr.CodeUnauthenticated {
				httpapi.WriteError(c, ae)
				return
			}
			if ma, merr := h.access.ResolveMerchantAccess(ctx, sess.UserID); merr == nil && ma != nil {
				access = &RefundAccess{MerchantID: ma.MerchantID, IsOwner: ma.IsOwner()}
			} else if merr != nil {
				mapped := apperr.From(merr)
				if mapped.Code == apperr.CodeUnauthenticated {
					httpapi.WriteError(c, mapped)
					return
				}
			}
		}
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
	in := RefundInput{
		AmountFen:      req.AmountFen,
		Reason:         req.Reason,
		IdempotencyKey: key,
	}
	role := ""
	if isAdmin {
		role = RolePlatformAdmin
	} else if access != nil {
		if access.IsOwner {
			role = user.RoleMerchantOwner
		} else {
			role = user.RoleMerchantStaff
		}
	}
	v, err := h.svc.RequestBookingRefund(ctx, actorFrom(c, sess, role), id, in, isAdmin, access)
	if err != nil {
		httpapi.WriteError(c, err)
		return
	}
	writeJSON(c, http.StatusOK, httpapi.RefundBookingResponse{
		Booking: BookingDTO(v.Booking, v.Items),
		Refund:  RefundDTO(v.Refund),
	})
}
