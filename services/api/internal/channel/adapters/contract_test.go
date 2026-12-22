package adapters_test

import (
	"context"
	"testing"
	"time"

	"github.com/imalvingao/DeliciousFood/services/api/internal/channel/adapter"
	"github.com/imalvingao/DeliciousFood/services/api/internal/channel/adapters/douyin"
	"github.com/imalvingao/DeliciousFood/services/api/internal/channel/adapters/kuaishou"
	"github.com/imalvingao/DeliciousFood/services/api/internal/channel/adapters/meituan"
	"github.com/imalvingao/DeliciousFood/services/api/internal/channel/adapters/mock"
	"github.com/imalvingao/DeliciousFood/services/api/internal/channel/adapters/wechat"
)

// adapterCase 描述一个适配器实例及其预期能力矩阵。
type adapterCase struct {
	name       string
	a          adapter.ChannelAdapter
	wantStatus map[string]adapter.CapabilityStatus
}

func allAdapters() []adapterCase {
	allSandbox := map[string]adapter.CapabilityStatus{}
	for _, n := range adapter.CapabilityNames() {
		allSandbox[n] = adapter.StatusSandbox
	}
	return []adapterCase{
		{name: "mock", a: mock.NewWithClock(func() time.Time { return fixedNow }), wantStatus: allSandbox},
		{name: "wechat", a: wechat.New(wechat.Config{}), wantStatus: map[string]adapter.CapabilityStatus{
			adapter.CapabilityLogin:     adapter.StatusUnauthorized,
			adapter.CapabilityShare:     adapter.StatusSandbox,
			adapter.CapabilityPayment:   adapter.StatusUnauthorized,
			adapter.CapabilityRefund:    adapter.StatusUnauthorized,
			adapter.CapabilityPublish:   adapter.StatusUnsupported,
			adapter.CapabilityAnalytics: adapter.StatusUnsupported,
		}},
		{name: "douyin", a: douyin.New(), wantStatus: map[string]adapter.CapabilityStatus{
			adapter.CapabilityLogin:     adapter.StatusUnauthorized,
			adapter.CapabilityShare:     adapter.StatusUnsupported,
			adapter.CapabilityPayment:   adapter.StatusUnsupported,
			adapter.CapabilityRefund:    adapter.StatusUnsupported,
			adapter.CapabilityPublish:   adapter.StatusUnauthorized,
			adapter.CapabilityAnalytics: adapter.StatusUnauthorized,
		}},
		{name: "kuaishou", a: kuaishou.New(), wantStatus: map[string]adapter.CapabilityStatus{
			adapter.CapabilityLogin:     adapter.StatusUnauthorized,
			adapter.CapabilityShare:     adapter.StatusUnsupported,
			adapter.CapabilityPayment:   adapter.StatusUnsupported,
			adapter.CapabilityRefund:    adapter.StatusUnsupported,
			adapter.CapabilityPublish:   adapter.StatusUnauthorized,
			adapter.CapabilityAnalytics: adapter.StatusUnauthorized,
		}},
		{name: "meituan", a: meituan.New(), wantStatus: map[string]adapter.CapabilityStatus{
			adapter.CapabilityLogin:     adapter.StatusUnsupported,
			adapter.CapabilityShare:     adapter.StatusUnsupported,
			adapter.CapabilityPayment:   adapter.StatusUnsupported,
			adapter.CapabilityRefund:    adapter.StatusUnsupported,
			adapter.CapabilityPublish:   adapter.StatusUnsupported,
			adapter.CapabilityAnalytics: adapter.StatusUnsupported,
		}},
	}
}

var fixedNow = time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)

// TestAdapterContract 对全部适配器执行同一套契约：能力矩阵合法、能力状态与调用错误码一致，
// 未授权/不支持错误为永久失败，可用能力返回确定性结果且不虚假声明真实接入。
func TestAdapterContract(t *testing.T) {
	ctx := context.Background()
	for _, tc := range allAdapters() {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.a.Provider(); got != tc.name {
				t.Fatalf("Provider() = %q, want %q", got, tc.name)
			}
			caps := tc.a.Capabilities()
			if err := caps.Validate(); err != nil {
				t.Fatalf("Capabilities().Validate() 失败: %v", err)
			}
			if len(caps) != len(adapter.CapabilityNames()) {
				t.Fatalf("能力数量 = %d, want %d", len(caps), len(adapter.CapabilityNames()))
			}
			for _, name := range adapter.CapabilityNames() {
				want := tc.wantStatus[name]
				if got := caps[name].Status; got != want {
					t.Errorf("capability %s status = %q, want %q", name, got, want)
				}
				if caps[name].Notes == "" {
					t.Errorf("capability %s 缺少 notes", name)
				}
			}
			wantUsable := tc.name == "mock" || tc.name == "wechat"
			if caps.HasUsable() != wantUsable {
				t.Errorf("HasUsable() = %v, want %v", caps.HasUsable(), wantUsable)
			}

			check := func(op string, err error, want adapter.CapabilityStatus) {
				t.Helper()
				switch want {
				case adapter.StatusUnsupported:
					if adapter.CodeOf(err) != adapter.CodeUnsupported {
						t.Errorf("%s: got err=%v code=%q, want %s", op, err, adapter.CodeOf(err), adapter.CodeUnsupported)
					}
					if !adapter.IsPermanent(err) {
						t.Errorf("%s: unsupported 应为永久错误", op)
					}
				case adapter.StatusUnauthorized:
					if adapter.CodeOf(err) != adapter.CodeUnauthorized {
						t.Errorf("%s: got err=%v code=%q, want %s", op, err, adapter.CodeOf(err), adapter.CodeUnauthorized)
					}
					if !adapter.IsPermanent(err) {
						t.Errorf("%s: unauthorized 应为永久错误", op)
					}
				default:
					if err != nil {
						t.Errorf("%s: 可用能力调用失败: %v (code=%s)", op, err, adapter.CodeOf(err))
					}
				}
			}

			lr, err := tc.a.Login(ctx, adapter.LoginRequest{Code: "code-1", AppID: "app", RedirectURI: "https://x", State: "s"})
			check("Login", err, caps[adapter.CapabilityLogin].Status)
			if err == nil {
				if lr.Provider != tc.name || lr.ExternalUserRef == "" || lr.SessionRef == "" || lr.ExpiresAt.IsZero() {
					t.Errorf("Login 结果不完整: %+v", lr)
				}
				if lr.ExternalUserRef == "code-1" {
					t.Errorf("Login 结果不应泄露原始 code")
				}
			}

			sr, err := tc.a.Share(ctx, adapter.ShareRequest{MerchantID: "m1", TaskID: "t1", ContentID: "c1", Title: "hello"})
			check("Share", err, caps[adapter.CapabilityShare].Status)
			if err == nil {
				if sr.Provider != tc.name || sr.ShareRef == "" || sr.URL == "" || !sr.Simulated {
					t.Errorf("Share 结果不完整: %+v", sr)
				}
			}

			pr, err := tc.a.CreatePayment(ctx, adapter.PaymentRequest{OrderID: "o1", AmountFen: 100, Subject: "套餐"})
			check("CreatePayment", err, caps[adapter.CapabilityPayment].Status)
			if err == nil && (pr.Provider != tc.name || pr.PaymentRef == "" || pr.PrepayID == "" || !pr.Simulated) {
				t.Errorf("CreatePayment 结果不完整: %+v", pr)
			}

			rr, err := tc.a.Refund(ctx, adapter.RefundRequest{PaymentRef: "p1", RefundID: "r1", AmountFen: 100})
			check("Refund", err, caps[adapter.CapabilityRefund].Status)
			if err == nil && (rr.Provider != tc.name || rr.RefundRef == "" || rr.Status == "" || !rr.Simulated) {
				t.Errorf("Refund 结果不完整: %+v", rr)
			}

			pub, err := tc.a.Publish(ctx, adapter.PublishRequest{TaskID: "t1", ContentID: "c1", AccountExternalID: "ext", Title: "标题", Body: "正文"})
			check("Publish", err, caps[adapter.CapabilityPublish].Status)
			if err == nil && (pub.Provider != tc.name || pub.PublishRef == "" || pub.PublishURL == "" || !pub.Simulated) {
				t.Errorf("Publish 结果不完整: %+v", pub)
			}

			an, err := tc.a.Analytics(ctx, adapter.AnalyticsRequest{ResourceType: "task", ResourceID: "t1", AccountExternalID: "ext"})
			check("Analytics", err, caps[adapter.CapabilityAnalytics].Status)
			if err == nil && (an.Provider != tc.name || an.ResourceID != "t1" || !an.Simulated) {
				t.Errorf("Analytics 结果不完整: %+v", an)
			}
		})
	}
}

// TestWeChatSkeletonUnauthorized 验证微信骨架在缺少配置或仅配置了凭证但未取得授权时
// 登录/支付/退款均返回 CHANNEL_UNAUTHORIZED，发布/分析返回 CHANNEL_UNSUPPORTED。
func TestWeChatSkeletonUnauthorized(t *testing.T) {
	ctx := context.Background()
	for _, cfg := range []wechat.Config{
		{},
		{AppID: "id", AppSecret: "secret"},
		{AppID: "id", AppSecret: "secret", MchID: "mch", APIV3Key: "key"},
	} {
		a := wechat.New(cfg)
		if _, err := a.Login(ctx, adapter.LoginRequest{Code: "c"}); adapter.CodeOf(err) != adapter.CodeUnauthorized {
			t.Errorf("cfg %+v Login code = %q, want CHANNEL_UNAUTHORIZED", cfg, adapter.CodeOf(err))
		}
		if _, err := a.CreatePayment(ctx, adapter.PaymentRequest{OrderID: "o", AmountFen: 1}); adapter.CodeOf(err) != adapter.CodeUnauthorized {
			t.Errorf("cfg %+v CreatePayment code = %q, want CHANNEL_UNAUTHORIZED", cfg, adapter.CodeOf(err))
		}
		if _, err := a.Refund(ctx, adapter.RefundRequest{PaymentRef: "p", RefundID: "r", AmountFen: 1}); adapter.CodeOf(err) != adapter.CodeUnauthorized {
			t.Errorf("cfg %+v Refund code = %q, want CHANNEL_UNAUTHORIZED", cfg, adapter.CodeOf(err))
		}
		// 能力矩阵中的说明应随配置变化，但状态保持 unauthorized。
		if caps := a.Capabilities(); caps[adapter.CapabilityLogin].Status != adapter.StatusUnauthorized {
			t.Errorf("cfg %+v login capability = %q", cfg, caps[adapter.CapabilityLogin].Status)
		}
	}
	if caps := wechat.New(wechat.Config{}).Capabilities(); caps[adapter.CapabilityPublish].Status != adapter.StatusUnsupported {
		t.Errorf("wechat publish capability = %q, want unsupported", caps[adapter.CapabilityPublish].Status)
	}
	if out, err := wechat.New(wechat.Config{}).Share(ctx, adapter.ShareRequest{MerchantID: "m", Title: "x"}); err != nil || out.ShareRef == "" {
		t.Errorf("wechat sandbox Share 应成功: out=%+v err=%v", out, err)
	}
}

// TestMockDeterminismAndFailure 验证 mock 适配器确定性单号与模拟失败标记。
func TestMockDeterminismAndFailure(t *testing.T) {
	ctx := context.Background()
	clock := func() time.Time { return fixedNow }
	a := mock.NewWithClock(clock)
	req := adapter.PublishRequest{TaskID: "task-1", ContentID: "content-1", AccountExternalID: "ext-1", Title: "标题"}
	p1, err := a.Publish(ctx, req)
	if err != nil {
		t.Fatalf("首次发布失败: %v", err)
	}
	p2, err := a.Publish(ctx, req)
	if err != nil || p1.PublishRef != p2.PublishRef || p1.PublishURL != p2.PublishURL {
		t.Fatalf("mock Publish 非确定性: %+v vs %+v err=%v", p1, p2, err)
	}
	if p1.PublishRef != adapter.DeterministicRef("MOCK-PUB", "task-1", "content-1", "ext-1", "标题") {
		t.Errorf("PublishRef = %q 与 DeterministicRef 不一致", p1.PublishRef)
	}
	if !p1.PublishedAt.Equal(fixedNow) {
		t.Errorf("PublishedAt = %v, want %v", p1.PublishedAt, fixedNow)
	}
	// 换输入必须得到不同单号。
	p3, _ := a.Publish(ctx, adapter.PublishRequest{TaskID: "task-2", ContentID: "content-1", AccountExternalID: "ext-1", Title: "标题"})
	if p3.PublishRef == p1.PublishRef {
		t.Errorf("不同任务应生成不同 PublishRef")
	}
	// [mock:fail] 模拟失败：CHANNEL_FAILED 且非永久错误（可重试）。
	for _, bad := range []adapter.PublishRequest{
		{TaskID: "t", Title: "标题" + adapter.MockFailMarker},
		{TaskID: "t", Title: "标题", Body: "正文 " + adapter.MockFailMarker},
	} {
		_, err := a.Publish(ctx, bad)
		if adapter.CodeOf(err) != adapter.CodeFailed {
			t.Errorf("fail marker err code = %q, want %s", adapter.CodeOf(err), adapter.CodeFailed)
		}
		if adapter.IsPermanent(err) {
			t.Errorf("mock 模拟失败应可重试（非永久错误）")
		}
	}
	// 其它能力确定性。
	l1, _ := a.Login(ctx, adapter.LoginRequest{Code: "c", AppID: "a"})
	l2, _ := a.Login(ctx, adapter.LoginRequest{Code: "c", AppID: "a"})
	if l1.ExternalUserRef != l2.ExternalUserRef || l1.SessionRef != l2.SessionRef {
		t.Errorf("mock Login 非确定性")
	}
	s1, _ := a.Share(ctx, adapter.ShareRequest{MerchantID: "m", TaskID: "t"})
	s2, _ := a.Share(ctx, adapter.ShareRequest{MerchantID: "m", TaskID: "t"})
	if s1.ShareRef != s2.ShareRef {
		t.Errorf("mock Share 非确定性")
	}
	pay1, _ := a.CreatePayment(ctx, adapter.PaymentRequest{OrderID: "o", AmountFen: 100, Subject: "s"})
	pay2, _ := a.CreatePayment(ctx, adapter.PaymentRequest{OrderID: "o", AmountFen: 100, Subject: "s"})
	if pay1.PaymentRef != pay2.PaymentRef {
		t.Errorf("mock CreatePayment 非确定性")
	}
	if _, err := a.CreatePayment(ctx, adapter.PaymentRequest{OrderID: "o", AmountFen: 0}); adapter.CodeOf(err) != adapter.CodeFailed {
		t.Errorf("0 金额下单应失败，code=%q", adapter.CodeOf(err))
	}
	ref1, _ := a.Refund(ctx, adapter.RefundRequest{PaymentRef: "p", RefundID: "r", AmountFen: 100})
	ref2, _ := a.Refund(ctx, adapter.RefundRequest{PaymentRef: "p", RefundID: "r", AmountFen: 100})
	if ref1.RefundRef != ref2.RefundRef || ref1.Status != "succeeded" {
		t.Errorf("mock Refund 非确定性或状态错误: %+v %+v", ref1, ref2)
	}
	if _, err := a.Refund(ctx, adapter.RefundRequest{PaymentRef: "", RefundID: "r", AmountFen: 100}); adapter.CodeOf(err) != adapter.CodeFailed {
		t.Errorf("缺少支付单号退款应失败，code=%q", adapter.CodeOf(err))
	}
	an1, _ := a.Analytics(ctx, adapter.AnalyticsRequest{ResourceType: "task", ResourceID: "r1", AccountExternalID: "e"})
	an2, _ := a.Analytics(ctx, adapter.AnalyticsRequest{ResourceType: "task", ResourceID: "r1", AccountExternalID: "e"})
	if an1.Views != an2.Views || an1.Clicks != an2.Clicks || an1.Bookings != an2.Bookings || an1.GMVFen != 0 {
		t.Errorf("mock Analytics 非确定性或 GMV 非零: %+v %+v", an1, an2)
	}
}

// TestDeterministicRefAndCapabilities 验证能力矩阵/错误辅助函数与确定性单号边界。
func TestDeterministicRefAndCapabilities(t *testing.T) {
	r1 := adapter.DeterministicRef("P", "a", "b")
	r2 := adapter.DeterministicRef("P", " a ", "b ")
	if r1 != r2 {
		t.Errorf("空白归一化后应同单号: %q vs %q", r1, r2)
	}
	if r1 == adapter.DeterministicRef("P", "a", "c") || r1 == adapter.DeterministicRef("Q", "a", "b") {
		t.Errorf("不同输入/前缀应产生不同单号")
	}
	if got := adapter.DeterministicRef("", "a"); len(got) != len("REF-")+20 {
		t.Errorf("空前缀应使用 REF，got=%q", got)
	}
	caps := adapter.Capabilities{adapter.CapabilityLogin: {Status: adapter.StatusProduction}}
	if !caps.Usable(adapter.CapabilityLogin) || caps.Usable(adapter.CapabilityShare) {
		t.Errorf("Usable 判断错误")
	}
	if !caps.HasUsable() {
		t.Errorf("production 能力应视为可用")
	}
	if err := caps.Validate(); err == nil {
		t.Errorf("缺少能力键时应校验失败")
	}
	if adapter.CapabilityStatus("bogus").Valid() {
		t.Errorf("非法能力状态不应通过校验")
	}
	if adapter.IsPermanent(adapter.Failed("x")) || adapter.IsPermanent(nil) {
		t.Errorf("CHANNEL_FAILED/nil 不应视为永久错误")
	}
	if adapter.CodeOf(adapter.Failed("x")) != adapter.CodeFailed {
		t.Errorf("Failed code 错误")
	}
}
