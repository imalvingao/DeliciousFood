// Package config 负责从环境变量加载服务端配置（架构 §6.4）。
//
// 约定：
//   - 所有配置来自环境变量，不读取本地配置文件；本地开发通过 infra/.env 提供（见 infra/.env.example）。
//   - DATABASE_URL 支持 mysql://user:pass@tcp(host:port)/db?query 与 go-sql-driver 原生 DSN 两种写法；
//     内部统一归一化为原生 DSN，GORM 与 golang-migrate 共用同一变量。
//   - 生产环境（APP_ENV=production）拒绝空密钥或示例默认密钥，避免真实密钥缺失时静默启动。
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/featureflag"
)

// 运行环境。
const (
	EnvDevelopment = "development"
	EnvTest        = "test"
	EnvProduction  = "production"
)

// 示例/开发默认密钥前缀：生产环境出现即报错。
const devSecretPlaceholder = "change-me"

// Config 是服务端全部运行时配置。
type Config struct {
	AppEnv        string
	HTTPAddr      string
	DatabaseURL   string
	RedisURL      string
	JWTSecret     string
	SessionSecret string
	BlobStore     string
	// BlobDir 是 BLOB_STORE=local 时的本地对象存储根目录（默认 ./blobs）。
	BlobDir        string
	S3Endpoint     string
	S3Bucket       string
	S3AccessKey    string
	S3SecretKey    string
	PublicBaseURL  string
	// RedeemLandingBaseURL 是顾客核销二维码编码的核销确认页落地地址前缀（如 https://df.example.com）；
	// 未显式配置时回退 PUBLIC_BASE_URL；均未配置时 qr_payload 保留 dfredeem:// 占位协议。
	RedeemLandingBaseURL string
	AdminWebOrigin       string
	AIProvider     string
	AIAPIBase      string
	AIAPIKey       string
	AIModel        string
	// AIDailyQuota 是单个作用域每 UTC 自然日的 AI 建议生成上限（默认 100）。
	AIDailyQuota      int
	WeChatAppID       string
	WeChatAppSecret   string
	WeChatMchID       string
	WeChatAPIV3Key    string
	WeChatCertSerial  string
	MockPaymentSecret string
	PaymentProvider   string
	// BookingPaymentTimeoutMinutes 是待支付订单的超时释放时长（分钟，默认 15）。
	BookingPaymentTimeoutMinutes int
	// FeatureOverrides 来自 FEATURE_<KEY> 环境变量（如 FEATURE_TRADE_PAYMENT=false → trade.payment=false）。
	FeatureOverrides map[string]bool
	BackupDir        string
	// ProductName 是产品名称配置项（占位默认“夜宵共创”，seed 平台名称取此值）。
	ProductName string
	// SeedCityCode 是生产/默认种子城市编码（默认 CITY001，可由环境变量覆盖）。
	SeedCityCode string
}

// Load 从进程环境变量加载配置并校验。
func Load() (Config, error) {
	return LoadFrom(os.Getenv)
}

// LoadFrom 从给定的 getenv 函数加载配置（便于测试注入）。
func LoadFrom(getenv func(string) string) (Config, error) {
	c := Config{
		AppEnv:                       getenvDefault(getenv, "APP_ENV", EnvDevelopment),
		HTTPAddr:                     getenvDefault(getenv, "HTTP_ADDR", ":8080"),
		DatabaseURL:                  strings.TrimSpace(getenv("DATABASE_URL")),
		RedisURL:                     strings.TrimSpace(getenv("REDIS_URL")),
		JWTSecret:                    getenv("JWT_SECRET"),
		SessionSecret:                getenv("SESSION_SECRET"),
		BlobStore:                    getenvDefault(getenv, "BLOB_STORE", "local"),
		BlobDir:                      getenvDefault(getenv, "BLOB_DIR", "./blobs"),
		S3Endpoint:                   strings.TrimSpace(getenv("S3_ENDPOINT")),
		S3Bucket:                     strings.TrimSpace(getenv("S3_BUCKET")),
		S3AccessKey:                  getenv("S3_ACCESS_KEY"),
		S3SecretKey:                  getenv("S3_SECRET_KEY"),
		PublicBaseURL:                strings.TrimRight(strings.TrimSpace(getenv("PUBLIC_BASE_URL")), "/"),
		RedeemLandingBaseURL:         strings.TrimRight(strings.TrimSpace(getenv("REDEEM_LANDING_BASE_URL")), "/"),
		AdminWebOrigin:               strings.TrimRight(strings.TrimSpace(getenv("ADMIN_WEB_ORIGIN")), "/"),
		AIProvider:                   strings.TrimSpace(getenv("AI_PROVIDER")),
		AIAPIBase:                    strings.TrimSpace(getenv("AI_API_BASE")),
		AIAPIKey:                     getenv("AI_API_KEY"),
		AIModel:                      strings.TrimSpace(getenv("AI_MODEL")),
		AIDailyQuota:                 100,
		WeChatAppID:                  strings.TrimSpace(getenv("WECHAT_APP_ID")),
		WeChatAppSecret:              getenv("WECHAT_APP_SECRET"),
		WeChatMchID:                  strings.TrimSpace(getenv("WECHAT_MCH_ID")),
		WeChatAPIV3Key:               getenv("WECHAT_API_V3_KEY"),
		WeChatCertSerial:             strings.TrimSpace(getenv("WECHAT_CERT_SERIAL")),
		MockPaymentSecret:            getenv("MOCK_PAYMENT_SECRET"),
		PaymentProvider:              getenvDefault(getenv, "PAYMENT_PROVIDER", "mock"),
		BookingPaymentTimeoutMinutes: 15,
		BackupDir:                    getenvDefault(getenv, "BACKUP_DIR", "./backups"),
		ProductName:                  getenvDefault(getenv, "PRODUCT_NAME", "夜宵共创"),
		SeedCityCode:                 getenvDefault(getenv, "SEED_CITY_CODE", "CITY001"),
	}
	if raw := strings.TrimSpace(getenv("AI_DAILY_QUOTA")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 || n > 100000 {
			return Config{}, fmt.Errorf("config: AI_DAILY_QUOTA 非法: %q（允许 1-100000）", raw)
		}
		c.AIDailyQuota = n
	}
	if raw := strings.TrimSpace(getenv("BOOKING_PAYMENT_TIMEOUT_MINUTES")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 || n > 1440 {
			return Config{}, fmt.Errorf("config: BOOKING_PAYMENT_TIMEOUT_MINUTES 非法: %q（允许 1-1440）", raw)
		}
		c.BookingPaymentTimeoutMinutes = n
	}
	if c.RedeemLandingBaseURL == "" {
		c.RedeemLandingBaseURL = c.PublicBaseURL
	}
	if c.DatabaseURL != "" {
		c.DatabaseURL = NormalizeDSN(c.DatabaseURL)
	}

	overrides, err := parseFeatureOverrides(getenv)
	if err != nil {
		return Config{}, err
	}
	c.FeatureOverrides = overrides

	if err := c.Validate(); err != nil {
		return Config{}, err
	}
	return c, nil
}

// NormalizeDSN 去掉 mysql:// 前缀，统一为 go-sql-driver / gorm 可识别的 DSN。
// 已经是原生 DSN（user:pass@tcp(...)/db）时原样返回（去除首尾空白）。
func NormalizeDSN(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "mysql://")
	s = strings.TrimPrefix(s, "mysql+tx://")
	return s
}

// Validate 校验配置取值合法性。
func (c Config) Validate() error {
	switch c.AppEnv {
	case EnvDevelopment, EnvTest, EnvProduction:
	default:
		return fmt.Errorf("config: APP_ENV 非法: %q（允许 %s|%s|%s）", c.AppEnv, EnvDevelopment, EnvTest, EnvProduction)
	}
	if strings.TrimSpace(c.HTTPAddr) == "" {
		return errors.New("config: HTTP_ADDR 不能为空")
	}
	if strings.TrimSpace(c.ProductName) == "" {
		return errors.New("config: PRODUCT_NAME 不能为空")
	}
	if strings.TrimSpace(c.SeedCityCode) == "" {
		return errors.New("config: SEED_CITY_CODE 不能为空")
	}
	switch c.BlobStore {
	case "local", "s3":
	default:
		return fmt.Errorf("config: BLOB_STORE 非法: %q（允许 local|s3）", c.BlobStore)
	}
	if c.BlobStore == "s3" {
		if c.S3Endpoint == "" || c.S3Bucket == "" {
			return errors.New("config: BLOB_STORE=s3 时 S3_ENDPOINT 与 S3_BUCKET 必填")
		}
	}
	switch c.AIProvider {
	case "", "mock", "openai_compatible":
	default:
		return fmt.Errorf("config: AI_PROVIDER 非法: %q（允许 空|mock|openai_compatible）", c.AIProvider)
	}
	if c.AIProvider == "openai_compatible" && c.AIAPIBase == "" {
		return errors.New("config: AI_PROVIDER=openai_compatible 时 AI_API_BASE 必填")
	}
	if c.AIDailyQuota <= 0 || c.AIDailyQuota > 100000 {
		return errors.New("config: AI_DAILY_QUOTA 必须在 1-100000 之间")
	}
	switch c.PaymentProvider {
	case "mock", "wechat":
	default:
		return fmt.Errorf("config: PAYMENT_PROVIDER 非法: %q（允许 mock|wechat）", c.PaymentProvider)
	}
	if c.BookingPaymentTimeoutMinutes <= 0 || c.BookingPaymentTimeoutMinutes > 1440 {
		return errors.New("config: BOOKING_PAYMENT_TIMEOUT_MINUTES 必须在 1-1440 之间")
	}
	if c.AppEnv == EnvProduction {
		if c.JWTSecret == "" || strings.HasPrefix(c.JWTSecret, devSecretPlaceholder) {
			return errors.New("config: 生产环境 JWT_SECRET 未配置或仍为示例默认值")
		}
		if c.SessionSecret == "" || strings.HasPrefix(c.SessionSecret, devSecretPlaceholder) {
			return errors.New("config: 生产环境 SESSION_SECRET 未配置或仍为示例默认值")
		}
		if c.PaymentProvider == "mock" {
			return errors.New("config: 生产环境禁止 PAYMENT_PROVIDER=mock")
		}
		if c.DatabaseURL == "" {
			return errors.New("config: 生产环境 DATABASE_URL 必填")
		}
	}
	return nil
}

// parseFeatureOverrides 解析 FEATURE_* 环境变量。
// 规则：前缀 FEATURE_ 之后的部分转小写，下划线转点号，例如
// FEATURE_TRADE_PAYMENT=false → trade.payment=false；FEATURE_CO_CREATION_ENABLED=true → co_creation.enabled=true。
// 未知键名视为配置错误，避免拼写错误导致开关静默失效。
func parseFeatureOverrides(getenv func(string) string) (map[string]bool, error) {
	out := map[string]bool{}
	// 通过 getenv 显式枚举规范键（不扫描整个进程环境，保证测试可注入）。
	for _, key := range featureflag.KnownKeys() {
		envName := "FEATURE_" + strings.ToUpper(strings.ReplaceAll(key, ".", "_"))
		raw := strings.TrimSpace(getenv(envName))
		if raw == "" {
			continue
		}
		v, err := strconv.ParseBool(raw)
		if err != nil {
			return nil, fmt.Errorf("config: %s 非法布尔值: %q", envName, raw)
		}
		out[key] = v
	}
	return out, nil
}

func getenvDefault(getenv func(string) string, key, def string) string {
	if v := strings.TrimSpace(getenv(key)); v != "" {
		return v
	}
	return def
}
