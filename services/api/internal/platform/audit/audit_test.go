package audit

import (
	"context"
	"testing"
)

func TestEventValidate(t *testing.T) {
	cases := []struct {
		name    string
		event   Event
		wantErr bool
	}{
		{name: "空 action 拒绝", event: Event{}, wantErr: true},
		{name: "空白 action 拒绝", event: Event{Action: "   "}, wantErr: true},
		{name: "合法 user", event: Event{Action: "city.create", ActorType: ActorTypeUser}, wantErr: false},
		{name: "合法 system（actor_type 为空默认 user）", event: Event{Action: "feature_flag.update"}, wantErr: false},
		{name: "合法 agent", event: Event{Action: "agent.bind", ActorType: ActorTypeAgent}, wantErr: false},
		{name: "非法 actor_type", event: Event{Action: "city.create", ActorType: "robot"}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.event.Validate()
			if tc.wantErr && err == nil {
				t.Fatalf("期望校验失败，实际通过")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("期望校验通过，实际失败: %v", err)
			}
		})
	}
}

func TestRecordRequiresTx(t *testing.T) {
	if err := Record(context.Background(), nil, Event{Action: "city.create"}); err == nil {
		t.Fatalf("事务外写审计应返回错误")
	}
}

func TestRecordRejectsInvalidEventBeforeDB(t *testing.T) {
	if err := Record(context.Background(), nil, Event{}); err == nil {
		t.Fatalf("空 action 应返回错误")
	}
}

func TestMarshalNullable(t *testing.T) {
	if v, err := marshalNullable(nil); err != nil || v != nil {
		t.Fatalf("nil 应序列化为 NULL: v=%v err=%v", v, err)
	}
	if v, err := marshalNullable(map[string]any{"a": 1}); err != nil || v != `{"a":1}` {
		t.Fatalf("map 序列化异常: v=%v err=%v", v, err)
	}
	if v, err := marshalNullable("x"); err != nil || v != `"x"` {
		t.Fatalf("string 序列化异常: v=%v err=%v", v, err)
	}
	if v, err := marshalNullable((*map[string]any)(nil)); err != nil || v != "null" && v != nil {
		t.Fatalf("nil 指针序列化异常: v=%v err=%v", v, err)
	}
	if v, err := marshalNullable(map[string]any{"bad": make(chan int)}); err == nil {
		t.Fatalf("不可序列化值应报错: v=%v", v)
	}
}

func TestNullableString(t *testing.T) {
	if nullableString("") != nil || nullableString("  ") != nil {
		t.Fatalf("空串应转 NULL")
	}
	if got := nullableString(" abc "); got != "abc" {
		t.Fatalf("应 trim: %v", got)
	}
}

func TestRecordStandaloneValidationAndNilDB(t *testing.T) {
	ctx := context.Background()
	// 非法事件（空 action）先于 DB 检查报错。
	if err := RecordStandalone(ctx, nil, Event{}); err == nil {
		t.Fatal("空 action 应报错")
	}
	if err := RecordStandalone(ctx, nil, Event{Action: "authz.denied", ActorType: "bogus"}); err == nil {
		t.Fatal("非法 actor_type 应报错")
	}
	// 合法事件但无 DB 连接 → 报错。
	if err := RecordStandalone(ctx, nil, Event{Action: "authz.denied", ActorType: ActorTypeUser}); err == nil {
		t.Fatal("nil DB 应报错")
	}
}
