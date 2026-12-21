// Package audit 提供审计日志写入封装：audit.Record(ctx, tx, event) 在业务事务内写 audit_log。
//
// 约定（架构 §3.1/§8.1）：
//   - 敏感操作（开关、授权、退款、费率、账本调整、审核/举报处理、隐私授权、组织变更）必须写审计；
//   - 审计写入与业务变更处于同一事务：业务回滚时审计一并回滚（tx 为 nil 时使用 ctx 中的事务）；
//   - audit_log 仅追加，数据库触发器禁止 UPDATE/DELETE。
package audit

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/idgen"
)

// 操作人类型（audit_log.actor_type CHECK）。
const (
	ActorTypeUser   = "user"
	ActorTypeAgent  = "agent"
	ActorTypeSystem = "system"
)

// Event 是一条待写入的审计事件。Before/After 为可 JSON 序列化的快照（nil 表示无）。
type Event struct {
	ActorID    string
	ActorType  string
	ActorRole  string
	ScopeType  string
	ScopeID    string
	Action     string
	TargetType string
	TargetID   string
	Before     any
	After      any
	RequestID  string
	IP         string
}

// Validate 校验事件必填项与枚举值。
func (e Event) Validate() error {
	if strings.TrimSpace(e.Action) == "" {
		return errors.New("audit: action 不能为空")
	}
	switch e.ActorType {
	case "", ActorTypeUser, ActorTypeAgent, ActorTypeSystem:
	default:
		return errors.New("audit: actor_type 非法")
	}
	return nil
}

// Record 在事务内追加一条 audit_log 记录。
//
// tx 非 nil 时直接使用 tx；否则使用 db.TxFrom(ctx)（要求 ctx 处于 WithTx 事务内，禁止在事务外写审计）。
func Record(ctx context.Context, tx *gorm.DB, event Event) error {
	if err := event.Validate(); err != nil {
		return err
	}
	conn := tx
	if conn == nil {
		conn = db.TxFrom(ctx)
	}
	if conn == nil {
		return errors.New("audit: 缺少数据库事务连接（审计必须在业务事务内写入）")
	}
	return insert(ctx, conn, event)
}

// RecordStandalone 在业务事务之外追加一条 audit_log 记录（独立连接自动提交）。
//
// 用于中间件层对未能进入业务事务的事件留痕：越权尝试（authz.denied）、功能开关拒绝
// （feature_flag.denied）、白名单拒绝（pilot_whitelist.denied）以及已完成请求的统一访问审计。
// 敏感业务变更仍必须使用 Record 在业务事务内写入，以保证与业务回滚一致。
func RecordStandalone(ctx context.Context, gdb *gorm.DB, event Event) error {
	if err := event.Validate(); err != nil {
		return err
	}
	if gdb == nil {
		return errors.New("audit: 缺少数据库连接")
	}
	conn := db.Conn(ctx, gdb)
	if conn == nil {
		return errors.New("audit: 缺少数据库连接")
	}
	return insert(ctx, conn, event)
}

func insert(ctx context.Context, conn *gorm.DB, event Event) error {
	if ctx != nil {
		conn = conn.WithContext(ctx)
	}
	actorType := event.ActorType
	if actorType == "" {
		actorType = ActorTypeUser
	}
	beforeJSON, err := marshalNullable(event.Before)
	if err != nil {
		return err
	}
	afterJSON, err := marshalNullable(event.After)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	const stmt = `INSERT INTO audit_log
(id, actor_id, actor_type, actor_role, scope_type, scope_id, action, target_type, target_id,
 before_json, after_json, request_id, ip, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	return conn.Exec(stmt,
		idgen.New(),
		nullableString(event.ActorID),
		actorType,
		nullableString(event.ActorRole),
		nullableString(event.ScopeType),
		nullableString(event.ScopeID),
		event.Action,
		nullableString(event.TargetType),
		nullableString(event.TargetID),
		beforeJSON,
		afterJSON,
		nullableString(event.RequestID),
		nullableString(event.IP),
		now,
		now,
	).Error
}

func nullableString(s string) any {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return s
}

func marshalNullable(v any) (any, error) {
	if v == nil {
		return nil, nil
	}
	raw, ok := v.(json.RawMessage)
	if ok {
		if len(raw) == 0 {
			return nil, nil
		}
		return string(raw), nil
	}
	if rawPtr, ok := v.(*json.RawMessage); ok {
		if rawPtr == nil || len(*rawPtr) == 0 {
			return nil, nil
		}
		return string(*rawPtr), nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if string(b) == "null" {
		return nil, nil
	}
	return string(b), nil
}
