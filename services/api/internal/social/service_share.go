package social

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/audit"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/storage"
	"github.com/imalvingao/DeliciousFood/services/api/internal/user"
)

// ShareCardTTL 是分享卡 token 有效期（默认 7 天）。
const ShareCardTTL = 7 * 24 * time.Hour

// ShareCardInput 是生成分享卡的输入。
type ShareCardInput struct {
	MerchantID string
	SessionID  string
	ContentID  string
	DishID     string
	Channel    string
}

// ShareEventInput 是分享事件上报输入。
type ShareEventInput struct {
	Channel        string
	EventType      string
	MerchantID     *string
	SessionID      *string
	ShareCardToken *string
	VisitorID      *string
	OccurredAt     *time.Time
	Metadata       map[string]any
}

func isValidShareChannel(ch string) bool {
	switch ch {
	case "miniapp", "moments", "other", "poster", "wechat":
		return true
	default:
		return false
	}
}

// mapShareEventType 将 API 事件类型映射为 share_event.event_type 与 event_log.event_type（纯函数）。
func mapShareEventType(apiType string, hasToken bool) (dbType, logType string, ok bool) {
	switch apiType {
	case "share":
		return ShareEventShareCreate, "share_created", true
	case "view":
		if hasToken {
			return ShareEventCardView, "share_card_viewed", true
		}
		return ShareEventLanding, "share_link_landing", true
	case "click":
		return ShareEventClick, "share_link_click", true
	case "booking":
		return ShareEventConvert, "share_converted", true
	default:
		return "", "", false
	}
}

// sensitiveMetaKeys 是禁止落库的敏感元数据键（避免泄露 openid/手机号等）。
var sensitiveMetaKeys = map[string]bool{
	"openid": true, "open_id": true, "unionid": true, "union_id": true,
	"phone": true, "mobile": true, "phone_number": true, "visitor_id": true,
	"session_key": true, "access_token": true, "token": true,
}

// sanitizeShareMetadata 过滤敏感键后复制元数据（纯函数）。
func sanitizeShareMetadata(meta map[string]any) map[string]any {
	if len(meta) == 0 {
		return map[string]any{}
	}
	out := make(map[string]any, len(meta))
	for k, v := range meta {
		if sensitiveMetaKeys[strings.ToLower(k)] {
			continue
		}
		out[k] = v
	}
	return out
}

func metaString(meta map[string]any, key string) string {
	if meta == nil {
		return ""
	}
	if v, ok := meta[key]; ok {
		if s, ok := v.(string); ok {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

// deriveShareDedupKey 生成分享事件去重键（纯函数）。
// 优先使用客户端显式 dedup_key / client_event_id（前缀化），否则按关键字段计算确定性哈希。
func deriveShareDedupKey(merchantID, sessionID, userRef, dbType, token, channel string, occurredAt time.Time, meta map[string]any) string {
	if v := metaString(meta, "dedup_key"); v != "" {
		return "share_event:dk:" + truncateStr(v, 230)
	}
	if v := metaString(meta, "client_event_id"); v != "" {
		return "share_event:cid:" + truncateStr(v, 230)
	}
	raw := strings.Join([]string{
		merchantID, sessionID, userRef, dbType, sha256Hex(token), channel,
		occurredAt.UTC().Format(time.RFC3339Nano),
	}, "|")
	return "share_event:" + sha256Hex(raw)
}

func payloadString(payload map[string]any, keys ...string) string {
	if payload == nil {
		return ""
	}
	for _, key := range keys {
		if v, ok := payload[key]; ok {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return ""
}

// CreateShareCard 生成签名分享卡令牌（sharer_ref 为哈希，不暴露用户原始标识）。
func (s *Service) CreateShareCard(ctx context.Context, actor Actor, access *user.MerchantAccess, in ShareCardInput) (*ShareCardData, *apperr.E) {
	if appErr := requireContentPermission(access); appErr != nil {
		return nil, appErr
	}
	merchantID := strings.TrimSpace(in.MerchantID)
	if merchantID == "" {
		return nil, apperr.Validation("merchant_id 不能为空")
	}
	if merchantID != access.MerchantID {
		return nil, apperr.Forbidden("不能为其他商户生成分享卡")
	}
	if _, appErr := s.merchantRow(ctx, merchantID); appErr != nil {
		return nil, appErr
	}
	var sessionID *string
	if sid := strings.TrimSpace(in.SessionID); sid != "" {
		if s.trade == nil {
			return nil, apperr.Internal("")
		}
		sess, err := s.trade.GetSessionByID(ctx, sid)
		if err != nil {
			return nil, dbErr(err)
		}
		if sess == nil || sess.MerchantID != merchantID {
			return nil, apperr.NotFound("场次不存在")
		}
		sessionID = &sid
	}
	var contentID *string
	if cid := strings.TrimSpace(in.ContentID); cid != "" {
		post, err := s.repo.GetContentByID(ctx, cid)
		if err != nil {
			return nil, dbErr(err)
		}
		if post == nil || post.DeletedAt != nil || post.MerchantID != merchantID {
			return nil, apperr.NotFound("内容不存在")
		}
		contentID = &cid
	}
	var dishID *string
	if did := strings.TrimSpace(in.DishID); did != "" {
		if s.trade == nil {
			return nil, apperr.Internal("")
		}
		dish, err := s.trade.GetDishByID(ctx, did)
		if err != nil {
			return nil, dbErr(err)
		}
		if dish == nil || dish.MerchantID != merchantID {
			return nil, apperr.NotFound("菜品不存在")
		}
		dishID = &did
	}
	channel := strings.TrimSpace(in.Channel)
	if channel == "" {
		channel = "wechat"
	}
	if !isValidShareChannel(channel) {
		return nil, apperr.Validation("channel 非法")
	}
	now := s.now()
	expires := now.Add(ShareCardTTL)
	sharerRef := hashUserRef("user", actor.UserID)
	payload := map[string]any{
		"merchant_id": merchantID, "sharer_ref": sharerRef, "channel_id": channel,
		"source": ShareSourceCard, "exp": expires.Unix(),
	}
	if sessionID != nil {
		payload["session_id"] = *sessionID
	}
	if contentID != nil {
		payload["content_id"] = *contentID
	}
	if dishID != nil {
		payload["dish_id"] = *dishID
	}
	token, err := storage.SignShareToken(s.shareSecret, payload)
	if err != nil {
		return nil, apperr.Internal("")
	}
	landingURL := s.publicBase + "/share/" + token
	imageURL := s.publicBase + "/share/cards/" + token + ".png"
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		ev := actor.event("merchant", merchantID, "share_card.create", "share_card", truncateTarget(token), nil, map[string]any{
			"merchant_id": merchantID, "session_id": sessionID, "content_id": contentID, "dish_id": dishID,
			"channel": channel, "sharer_ref": sharerRef, "expires_at": expires,
		})
		return audit.Record(ctx, tx, ev)
	})
	if txErr != nil {
		return nil, apperr.From(txErr)
	}
	return &ShareCardData{
		Token: token, ExpiresAt: expires, LandingURL: landingURL, ImageURL: imageURL,
		MerchantID: merchantID, SessionID: sessionID, ContentID: contentID, DishID: dishID,
	}, nil
}

// ResolveShareToken 解析分享卡 token（公开接口；无效/过期返回 Valid=false，不报错）。
func (s *Service) ResolveShareToken(_ context.Context, token string) ShareResolveData {
	payload, ok := storage.ParseShareToken(s.shareSecret, strings.TrimSpace(token), s.now())
	if !ok {
		return ShareResolveData{Valid: false}
	}
	mid := payloadString(payload, "merchant_id", "mid")
	if mid == "" {
		return ShareResolveData{Valid: false}
	}
	sid := payloadString(payload, "session_id", "sid")
	cid := payloadString(payload, "content_id", "cid")
	did := payloadString(payload, "dish_id", "dish")
	rid := payloadString(payload, "sharer_ref", "rid")
	ch := payloadString(payload, "channel_id", "ch")
	source := payloadString(payload, "source")
	if source == "" {
		source = ShareSourceCard
	}
	attr := map[string]any{
		"sharer_ref": rid, "channel": ch, "channel_id": ch, "source": source, "merchant_id": mid,
	}
	if sid != "" {
		attr["session_id"] = sid
	}
	if cid != "" {
		attr["content_id"] = cid
	}
	if did != "" {
		attr["dish_id"] = did
	}
	return ShareResolveData{
		Valid: true, MerchantID: mid, SessionID: sid, ContentID: cid,
		SharerRef: rid, Channel: ch, Source: source, Attribution: attr,
	}
}

// IngestShareEvent 记录分享归因事件：share_event 与 event_log 均按 dedup_key 幂等。
func (s *Service) IngestShareEvent(ctx context.Context, optionalUserID string, in ShareEventInput) (*ShareEventRow, *apperr.E) {
	channel := strings.TrimSpace(in.Channel)
	if !isValidShareChannel(channel) {
		return nil, apperr.Validation("channel 非法")
	}
	apiEventType := strings.TrimSpace(in.EventType)
	now := s.now()

	// 解析分享 token（可选）。
	var tokenStr, tokenMid, tokenSid, tokenCid string
	hasToken := false
	if in.ShareCardToken != nil && strings.TrimSpace(*in.ShareCardToken) != "" {
		tokenStr = strings.TrimSpace(*in.ShareCardToken)
		payload, ok := storage.ParseShareToken(s.shareSecret, tokenStr, now)
		if !ok {
			return nil, apperr.Validation("分享令牌无效或已过期")
		}
		tokenMid = payloadString(payload, "merchant_id", "mid")
		tokenSid = payloadString(payload, "session_id", "sid")
		tokenCid = payloadString(payload, "content_id", "cid")
		hasToken = tokenMid != ""
	}
	dbType, logType, ok := mapShareEventType(apiEventType, hasToken)
	if !ok {
		return nil, apperr.Validation("event_type 非法")
	}

	merchantID := ""
	if in.MerchantID != nil {
		merchantID = strings.TrimSpace(*in.MerchantID)
	}
	if merchantID != "" && tokenMid != "" && merchantID != tokenMid {
		return nil, apperr.Validation("merchant_id 与分享令牌不一致")
	}
	if merchantID == "" {
		merchantID = tokenMid
	}
	sessionID := ""
	if in.SessionID != nil {
		sessionID = strings.TrimSpace(*in.SessionID)
	}
	if sessionID == "" {
		sessionID = tokenSid
	}
	contentID := tokenCid
	if contentID == "" {
		contentID = metaString(in.Metadata, "content_id")
	}

	var platformID, cityID string
	if merchantID != "" {
		m, appErr := s.merchantRow(ctx, merchantID)
		if appErr != nil {
			return nil, appErr
		}
		platformID, cityID = m.PlatformID, m.CityID
	}

	// user_ref：始终存哈希后的引用，绝不落原始 openid/手机号/访客标识。
	visitor := ""
	if in.VisitorID != nil {
		visitor = strings.TrimSpace(*in.VisitorID)
	}
	userRef := ""
	switch {
	case visitor != "":
		userRef = hashUserRef("visitor", visitor)
	case strings.TrimSpace(optionalUserID) != "":
		userRef = hashUserRef("user", optionalUserID)
	default:
		userRef = hashUserRef("anon", channel)
	}

	source := channel
	if hasToken {
		source = ShareSourceCard
	}
	occurredAt := now
	if in.OccurredAt != nil {
		occurredAt = in.OccurredAt.UTC()
	}
	dedup := deriveShareDedupKey(merchantID, sessionID, userRef, dbType, tokenStr, channel, occurredAt, in.Metadata)

	var targetType, targetID *string
	if contentID != "" {
		tt, ti := ModerationTargetContentPost, contentID
		targetType, targetID = &tt, &ti
	}

	newRow := &ShareEventRow{
		ID:         newID(),
		PlatformID: nilIfEmpty(platformID), CityID: nilIfEmpty(cityID), MerchantID: nilIfEmpty(merchantID),
		SessionID: nilIfEmpty(sessionID), UserRef: userRef, Source: source, EventType: dbType,
		ShareToken: nilIfEmpty(tokenStr), TargetType: targetType, TargetID: targetID,
		OccurredAt: occurredAt, DedupKey: dedup, CreatedAt: now,
	}
	props := map[string]any{
		"merchant_id": merchantID, "session_id": sessionID, "content_id": contentID,
		"channel": channel, "source": source, "event_type": apiEventType,
		"share_event_type": dbType, "user_ref": userRef,
		"metadata": sanitizeShareMetadata(in.Metadata),
	}
	propsJSON := marshalJSON(props)

	var result *ShareEventRow
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		inserted, err := s.repo.InsertShareEventIgnore(ctx, newRow)
		if err != nil {
			return err
		}
		if !inserted {
			existing, err := s.repo.GetShareEventByDedup(ctx, dedup)
			if err != nil {
				return err
			}
			if existing != nil {
				result = existing
				return nil
			}
			result = newRow
			return nil
		}
		result = newRow
		d := dedup
		return s.repo.InsertEventLogIgnore(ctx, &EventLogRow{
			ID: newID(), PlatformID: nilIfEmpty(platformID), CityID: nilIfEmpty(cityID),
			MerchantID: nilIfEmpty(merchantID), SessionID: nilIfEmpty(sessionID),
			UserRef: strCopy(userRef), Source: source, EventType: logType,
			PropertiesJSON: propsJSON, OccurredAt: occurredAt, DedupKey: &d, CreatedAt: now,
		})
	})
	if txErr != nil {
		return nil, apperr.From(txErr)
	}
	return result, nil
}
