package config

import (
	"strings"
	"testing"
)

func envMap(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadDefaults(t *testing.T) {
	c, err := LoadFrom(envMap(nil))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.AppEnv != EnvDevelopment {
		t.Errorf("AppEnv = %q", c.AppEnv)
	}
	if c.HTTPAddr != ":8080" {
		t.Errorf("HTTPAddr = %q", c.HTTPAddr)
	}
	if c.BlobStore != "local" {
		t.Errorf("BlobStore = %q", c.BlobStore)
	}
	if c.PaymentProvider != "mock" {
		t.Errorf("PaymentProvider = %q", c.PaymentProvider)
	}
	if c.BackupDir != "./backups" {
		t.Errorf("BackupDir = %q", c.BackupDir)
	}
	if c.BlobDir != "./blobs" {
		t.Errorf("BlobDir = %q", c.BlobDir)
	}
	if c.ProductName != "夜宵共创" {
		t.Errorf("ProductName = %q, want 夜宵共创", c.ProductName)
	}
	if c.SeedCityCode != "CITY001" {
		t.Errorf("SeedCityCode = %q, want CITY001", c.SeedCityCode)
	}
}

func TestLoadProductNameAndSeedCityCodeOverride(t *testing.T) {
	c, err := LoadFrom(envMap(map[string]string{
		"PRODUCT_NAME":   "测试产品",
		"SEED_CITY_CODE": "CITY002",
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.ProductName != "测试产品" {
		t.Errorf("ProductName = %q", c.ProductName)
	}
	if c.SeedCityCode != "CITY002" {
		t.Errorf("SeedCityCode = %q", c.SeedCityCode)
	}
}

func TestRedeemLandingBaseURLFallback(t *testing.T) {
	c, err := LoadFrom(envMap(map[string]string{
		"PUBLIC_BASE_URL": "https://df.example.com/",
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.RedeemLandingBaseURL != "https://df.example.com" {
		t.Errorf("RedeemLandingBaseURL = %q, want fallback to PublicBaseURL", c.RedeemLandingBaseURL)
	}

	override, err := LoadFrom(envMap(map[string]string{
		"PUBLIC_BASE_URL":         "https://df.example.com",
		"REDEEM_LANDING_BASE_URL": "https://redeem.example.com/",
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if override.RedeemLandingBaseURL != "https://redeem.example.com" {
		t.Errorf("RedeemLandingBaseURL = %q, want explicit REDEEM_LANDING_BASE_URL", override.RedeemLandingBaseURL)
	}

	empty, err := LoadFrom(envMap(nil))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if empty.RedeemLandingBaseURL != "" {
		t.Errorf("RedeemLandingBaseURL = %q, want empty when neither configured", empty.RedeemLandingBaseURL)
	}
}

func TestNormalizeDSN(t *testing.T) {
	cases := []struct{ in, want string }{
		{"mysql://u:p@tcp(127.0.0.1:3306)/db?parseTime=true", "u:p@tcp(127.0.0.1:3306)/db?parseTime=true"},
		{"  u:p@tcp(127.0.0.1:3306)/db  ", "u:p@tcp(127.0.0.1:3306)/db"},
		{"mysql://u:p@tcp(mysql:3306)/db", "u:p@tcp(mysql:3306)/db"},
	}
	for _, tc := range cases {
		if got := NormalizeDSN(tc.in); got != tc.want {
			t.Errorf("NormalizeDSN(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestLoadFeatureOverrides(t *testing.T) {
	c, err := LoadFrom(envMap(map[string]string{
		"FEATURE_BILLING_SAAS_FEE":              "true",
		"FEATURE_CITY_AGENT_ENABLED":            "false",
		"FEATURE_CO_CREATION_ENABLED":           "true",
		"FEATURE_CITY_OFFICIAL_ACCOUNT_ENABLED": "false",
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if v, ok := c.FeatureOverrides["billing.saas_fee"]; !ok || !v {
		t.Errorf("billing.saas_fee = %v, %v", v, ok)
	}
	if v, ok := c.FeatureOverrides["city_agent.enabled"]; !ok || v {
		t.Errorf("city_agent.enabled = %v, %v", v, ok)
	}
	if v, ok := c.FeatureOverrides["co_creation.enabled"]; !ok || !v {
		t.Errorf("co_creation.enabled = %v, %v", v, ok)
	}
	if v, ok := c.FeatureOverrides["city_official_account.enabled"]; !ok || v {
		t.Errorf("city_official_account.enabled = %v, %v", v, ok)
	}
}

func TestLoadInvalidFeatureOverride(t *testing.T) {
	_, err := LoadFrom(envMap(map[string]string{"FEATURE_TRADE_PAYMENT": "not-a-bool"}))
	if err == nil || !strings.Contains(err.Error(), "FEATURE_TRADE_PAYMENT") {
		t.Fatalf("err = %v, want FEATURE_TRADE_PAYMENT error", err)
	}
}

func TestValidateRejectsProductionWithDevDefaults(t *testing.T) {
	_, err := LoadFrom(envMap(map[string]string{
		"APP_ENV":          "production",
		"DATABASE_URL":     "u:p@tcp(db:3306)/x",
		"JWT_SECRET":       "change-me-dev-only",
		"SESSION_SECRET":   "change-me-dev-only",
		"PAYMENT_PROVIDER": "wechat",
	}))
	if err == nil {
		t.Fatal("expected error for production with dev secrets")
	}
	if !strings.Contains(err.Error(), "JWT_SECRET") && !strings.Contains(err.Error(), "SESSION_SECRET") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestValidateProductionRejectsMockPayment(t *testing.T) {
	_, err := LoadFrom(envMap(map[string]string{
		"APP_ENV":          "production",
		"DATABASE_URL":     "u:p@tcp(db:3306)/x",
		"JWT_SECRET":       "real-jwt-secret",
		"SESSION_SECRET":   "real-session-secret",
		"PAYMENT_PROVIDER": "mock",
	}))
	if err == nil || !strings.Contains(err.Error(), "PAYMENT_PROVIDER") {
		t.Fatalf("err = %v, want mock payment rejected in production", err)
	}
}

func TestValidateProductionOK(t *testing.T) {
	_, err := LoadFrom(envMap(map[string]string{
		"APP_ENV":          "production",
		"DATABASE_URL":     "u:p@tcp(db:3306)/x",
		"JWT_SECRET":       "real-jwt-secret",
		"SESSION_SECRET":   "real-session-secret",
		"PAYMENT_PROVIDER": "wechat",
		"BLOB_STORE":       "s3",
		"S3_ENDPOINT":      "https://s3.example",
		"S3_BUCKET":        "bucket",
		"AI_PROVIDER":      "openai_compatible",
		"AI_API_BASE":      "https://api.example/v1",
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestValidateRejectsInvalidEnums(t *testing.T) {
	cases := []struct{ key, val, wantSub string }{
		{"APP_ENV", "staging", "APP_ENV"},
		{"BLOB_STORE", "ftp", "BLOB_STORE"},
		{"AI_PROVIDER", "unknown", "AI_PROVIDER"},
		{"PAYMENT_PROVIDER", "alipay", "PAYMENT_PROVIDER"},
		{"AI_PROVIDER", "openai_compatible", "AI_API_BASE"},
		{"BLOB_STORE", "s3", "S3_ENDPOINT"},
		{"AI_DAILY_QUOTA", "0", "AI_DAILY_QUOTA"},
		{"AI_DAILY_QUOTA", "abc", "AI_DAILY_QUOTA"},
	}
	for _, tc := range cases {
		_, err := LoadFrom(envMap(map[string]string{tc.key: tc.val}))
		if err == nil || !strings.Contains(err.Error(), tc.wantSub) {
			t.Errorf("%s=%q: err = %v, want mention %q", tc.key, tc.val, err, tc.wantSub)
		}
	}
}
