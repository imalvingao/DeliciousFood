package loginadapter_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	channel "github.com/imalvingao/DeliciousFood/services/api/internal/channel/loginadapter"
	"github.com/imalvingao/DeliciousFood/services/api/internal/channel/loginadapter/adapters/douyin"
	"github.com/imalvingao/DeliciousFood/services/api/internal/channel/loginadapter/adapters/kuaishou"
	"github.com/imalvingao/DeliciousFood/services/api/internal/channel/loginadapter/adapters/meituan"
	"github.com/imalvingao/DeliciousFood/services/api/internal/channel/loginadapter/adapters/mock"
	"github.com/imalvingao/DeliciousFood/services/api/internal/channel/loginadapter/adapters/wechat"
	"github.com/imalvingao/DeliciousFood/services/api/internal/channel/loginadapter/builtin"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
)

func TestDefaultRegistryContainsAllAdapters(t *testing.T) {
	r := builtin.NewDefaultRegistry(builtin.WeChatConfig{})
	got := r.Providers()
	want := []string{"douyin", "kuaishou", "meituan", "mock", "wechat"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("providers = %v, want %v", got, want)
	}
	for _, p := range want {
		if _, ok := r.Get(p); !ok {
			t.Fatalf("missing adapter %q", p)
		}
	}
	if a, ok := r.AdapterForLogin("wechat_miniapp"); !ok || a.Provider() != "wechat" {
		t.Fatalf("wechat_miniapp should map to wechat adapter, got %v %v", a, ok)
	}
	if a, ok := r.AdapterForLogin("wechat_oa"); !ok || a.Provider() != "wechat" {
		t.Fatalf("wechat_oa should map to wechat adapter, got %v %v", a, ok)
	}
	if a, ok := r.AdapterForLogin("mock"); !ok || a.Provider() != "mock" {
		t.Fatalf("mock should map to mock adapter, got %v %v", a, ok)
	}
	if _, ok := r.AdapterForLogin("password"); ok {
		t.Fatal("password must not map to channel adapter")
	}
	if _, ok := r.AdapterForLogin("unknown_provider"); ok {
		t.Fatal("unknown provider must not map to channel adapter")
	}
}

func TestRegistryNilSafe(t *testing.T) {
	var r *channel.Registry
	if _, ok := r.Get("mock"); ok {
		t.Fatal("nil registry Get should return false")
	}
	if got := r.Providers(); got != nil {
		t.Fatalf("nil registry Providers = %v", got)
	}
	if _, ok := r.AdapterForLogin("mock"); ok {
		t.Fatal("nil registry AdapterForLogin should return false")
	}
}

func TestMockLoginDeterministicAndDistinct(t *testing.T) {
	a := mock.New()
	ctx := context.Background()
	r1, err := a.Login(ctx, channel.LoginRequest{AppID: "app1", Code: "code-A"})
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	r2, err := a.Login(ctx, channel.LoginRequest{AppID: "app1", Code: "code-A"})
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	if r1.ExternalSubject == "" || r1.ExternalSubject != r2.ExternalSubject {
		t.Fatalf("mock external_subject must be deterministic: %q vs %q", r1.ExternalSubject, r2.ExternalSubject)
	}
	if !strings.HasPrefix(r1.ExternalSubject, "mock_") {
		t.Fatalf("mock subject prefix: %q", r1.ExternalSubject)
	}
	r3, err := a.Login(ctx, channel.LoginRequest{AppID: "app1", Code: "code-B"})
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	if r3.ExternalSubject == r1.ExternalSubject {
		t.Fatal("different code must produce different mock subject")
	}
	if _, err := a.Login(ctx, channel.LoginRequest{Code: "  "}); err == nil {
		t.Fatal("empty code must fail")
	}
	caps := a.Capabilities()
	if caps.Login.Status != channel.StatusSandbox {
		t.Fatalf("mock login capability = %q", caps.Login.Status)
	}
	if caps.Payment.Status == channel.StatusProduction || caps.Publish.Status == channel.StatusProduction {
		t.Fatal("mock must never claim production")
	}
	if _, err := a.Share(ctx, channel.ShareRequest{}); !errors.Is(err, channel.ErrUnsupported) {
		t.Fatalf("mock share err = %v", err)
	}
	if _, err := a.Publish(ctx, channel.PublishRequest{}); !errors.Is(err, channel.ErrUnsupported) {
		t.Fatalf("mock publish err = %v", err)
	}
	an, err := a.Analytics(ctx, channel.AnalyticsRequest{})
	if err != nil || an.Available {
		t.Fatalf("mock analytics = %+v, %v", an, err)
	}
}

func TestWeChatMissingConfigUnauthorized(t *testing.T) {
	for _, tc := range []struct {
		name string
		cfg  wechat.Config
	}{
		{"empty", wechat.Config{}},
		{"only appid", wechat.Config{AppID: "wx123"}},
		{"only secret", wechat.Config{AppSecret: "sec"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := wechat.New(tc.cfg)
			if got := a.Capabilities().Login.Status; got != channel.StatusUnauthorized {
				t.Fatalf("login capability = %q, want unauthorized", got)
			}
			_, err := a.Login(context.Background(), channel.LoginRequest{Code: "abc"})
			if !errors.Is(err, channel.ErrUnauthorized) {
				t.Fatalf("login err = %v, want ErrUnauthorized", err)
			}
			if _, err := a.CreatePayment(context.Background(), channel.PayRequest{}); !errors.Is(err, channel.ErrUnauthorized) {
				t.Fatalf("payment err = %v", err)
			}
		})
	}
}

func TestWeChatLoginSuccess(t *testing.T) {
	var gotAppID, gotSecret, gotCode, gotGrant string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		gotAppID, gotSecret, gotCode, gotGrant = q.Get("appid"), q.Get("secret"), q.Get("js_code"), q.Get("grant_type")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"openid":      "oTestOpenID",
			"unionid":     "uTestUnion",
			"session_key": "sk",
		})
	}))
	defer srv.Close()

	a := wechat.New(wechat.Config{AppID: "wx-app", AppSecret: "wx-secret", Code2SessionURL: srv.URL, HTTPClient: srv.Client()})
	if a.Capabilities().Login.Status != channel.StatusSandbox {
		t.Fatalf("configured wechat login capability = %q", a.Capabilities().Login.Status)
	}
	res, err := a.Login(context.Background(), channel.LoginRequest{AppID: "wx-app", Code: "code-1"})
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	if res.ExternalSubject != "oTestOpenID" || res.UnionID != "uTestUnion" {
		t.Fatalf("result = %+v", res)
	}
	if gotAppID != "wx-app" || gotSecret != "wx-secret" || gotCode != "code-1" || gotGrant != "authorization_code" {
		t.Fatalf("query mismatch: appid=%q code=%q grant=%q", gotAppID, gotCode, gotGrant)
	}

	// app_id 与配置不一致 → 校验失败，不发起调用。
	if _, err := a.Login(context.Background(), channel.LoginRequest{AppID: "other", Code: "code-1"}); err == nil {
		t.Fatal("mismatched app_id must fail")
	}
	var ae *apperr.E
	if _, err := a.Login(context.Background(), channel.LoginRequest{AppID: "wx-app", Code: "code-1"}); err != nil {
		t.Fatalf("unexpected: %v", err)
	} else if errors.As(err, &ae) {
		t.Fatalf("unexpected apperr: %v", ae)
	}
}

func TestWeChatLoginErrorCodes(t *testing.T) {
	cases := []struct {
		name string
		body string
		want error
	}{
		{"invalid code", `{"errcode":40029,"errmsg":"invalid code"}`, channel.ErrUnauthorized},
		{"no openid", `{"errcode":0}`, channel.ErrUnauthorized},
		{"bad json", `not-json`, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			a := wechat.New(wechat.Config{AppID: "wx-app", AppSecret: "wx-secret", Code2SessionURL: srv.URL, HTTPClient: srv.Client()})
			_, err := a.Login(context.Background(), channel.LoginRequest{Code: "c"})
			if err == nil {
				t.Fatal("expected error")
			}
			if tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if strings.Contains(err.Error(), "wx-secret") {
				t.Fatal("error message must not leak secret")
			}
		})
	}
	// 非 2xx → 依赖不可用
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) }))
	defer srv.Close()
	a := wechat.New(wechat.Config{AppID: "wx-app", AppSecret: "wx-secret", Code2SessionURL: srv.URL, HTTPClient: srv.Client()})
	_, err := a.Login(context.Background(), channel.LoginRequest{Code: "c"})
	var ae *apperr.E
	if !errors.As(err, &ae) || ae.Code != apperr.CodeDependencyUnavailable {
		t.Fatalf("non-2xx err = %v, want DEPENDENCY_UNAVAILABLE", err)
	}
}

func TestWeChatUnsupportedCapabilities(t *testing.T) {
	a := wechat.New(wechat.Config{})
	if _, err := a.Publish(context.Background(), channel.PublishRequest{}); !errors.Is(err, channel.ErrUnsupported) {
		t.Fatalf("publish err = %v", err)
	}
	if _, err := a.Share(context.Background(), channel.ShareRequest{}); !errors.Is(err, channel.ErrUnsupported) {
		t.Fatalf("share err = %v", err)
	}
	if an, err := a.Analytics(context.Background(), channel.AnalyticsRequest{}); err != nil || an.Available {
		t.Fatalf("analytics = %+v, %v", an, err)
	}
}

func TestPlaceholderAdaptersUnsupported(t *testing.T) {
	ctx := context.Background()
	for _, a := range []channel.ChannelAdapter{douyin.New(), kuaishou.New(), meituan.New()} {
		caps := a.Capabilities()
		if caps.Login.Status != channel.StatusUnsupported {
			t.Fatalf("%s login status = %q", a.Provider(), caps.Login.Status)
		}
		if _, err := a.Login(ctx, channel.LoginRequest{Code: "x"}); !errors.Is(err, channel.ErrUnsupported) {
			t.Fatalf("%s login err = %v", a.Provider(), err)
		}
		if _, err := a.Publish(ctx, channel.PublishRequest{}); !errors.Is(err, channel.ErrUnsupported) {
			t.Fatalf("%s publish err = %v", a.Provider(), err)
		}
		if an, err := a.Analytics(ctx, channel.AnalyticsRequest{}); err != nil || an.Available {
			t.Fatalf("%s analytics = %+v, %v", a.Provider(), an, err)
		}
	}
}
