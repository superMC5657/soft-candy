package config

import (
	"os"
	"strings"
	"time"
)

// Config 全部来自环境变量，部署时由 systemd 注入，或按 APP_ENV 加载 .env.*（共识第 5 节单机部署）
type Config struct {
	Port        string
	SiteBaseURL string // 支付回跳与回调拼接用，生产为 https://已备案域名

	StoreDriver string // postgres | memory（memory 仅本地联调）
	DatabaseURL string

	UploadDir string // 管理端上传图片的本地目录，经 /uploads 静态服务；数据库只存 URL

	// 安装包存储：local（默认，写 UPLOAD_DIR 并经 /uploads 服务）或 oss（阿里云 OSS 直传）。
	StorageDriver          string
	StorageOSSBucket       string
	StorageOSSEndpoint     string
	StorageOSSAccessKeyID  string
	StorageOSSAccessSecret string
	StorageOSSCDNBaseURL   string

	PaymentProvider   string // mock | hupijiao
	HupijiaoAppID     string
	HupijiaoSecret    string
	HupijiaoAPIURL    string
	HupijiaoRefundURL string
	OrderExpiry       time.Duration // pending 订单超时时间，契约建议 30 分钟

	MailProvider string // console | smtp
	SMTPHost     string
	SMTPPort     string
	SMTPUser     string
	SMTPPass     string
	SMTPFrom     string

	// 管理后台（共识第 6 节：单管理员 + 密码 + 可选 TOTP + JWT 短令牌）
	AdminPassword    string
	AdminTOTPEnabled bool
	AdminTOTPSecret  string // Base32
	AdminJWTSecret   string
	AdminTokenTTL    time.Duration
}

func Load() *Config {
	loadEnvFiles()

	return &Config{
		Port:        env("PORT", "8080"),
		SiteBaseURL: env("SITE_BASE_URL", "http://localhost:8080"),

		StoreDriver: env("STORE_DRIVER", "memory"),
		DatabaseURL: os.Getenv("DATABASE_URL"),

		UploadDir: env("UPLOAD_DIR", "uploads"),

		StorageDriver:          env("STORAGE_DRIVER", "local"),
		StorageOSSBucket:       os.Getenv("STORAGE_OSS_BUCKET"),
		StorageOSSEndpoint:     env("STORAGE_OSS_ENDPOINT", "https://oss-cn-hangzhou.aliyuncs.com"),
		StorageOSSAccessKeyID:  os.Getenv("STORAGE_OSS_ACCESS_KEY_ID"),
		StorageOSSAccessSecret: os.Getenv("STORAGE_OSS_ACCESS_KEY_SECRET"),
		StorageOSSCDNBaseURL:   os.Getenv("STORAGE_OSS_CDN_BASE_URL"),

		PaymentProvider:   env("PAYMENT_PROVIDER", "mock"),
		HupijiaoAppID:     os.Getenv("HUPIJIAO_APPID"),
		HupijiaoSecret:    os.Getenv("HUPIJIAO_APPSECRET"),
		HupijiaoAPIURL:    env("HUPIJIAO_API_URL", "https://api.xunhupay.com/payment/do.html"),
		HupijiaoRefundURL: env("HUPIJIAO_REFUND_URL", "https://api.xunhupay.com/payment/refund.html"),
		OrderExpiry:       30 * time.Minute,

		MailProvider: env("MAIL_PROVIDER", "console"),
		SMTPHost:     env("SMTP_HOST", "smtp.qq.com"),
		SMTPPort:     env("SMTP_PORT", "587"),
		SMTPUser:     os.Getenv("SMTP_USER"),
		SMTPPass:     os.Getenv("SMTP_PASS"),
		SMTPFrom:     env("SMTP_FROM", os.Getenv("SMTP_USER")),

		AdminPassword:    os.Getenv("ADMIN_PASSWORD"),
		AdminTOTPEnabled: envBool("ADMIN_TOTP_ENABLED", true),
		AdminTOTPSecret:  os.Getenv("ADMIN_TOTP_SECRET"),
		AdminJWTSecret:   os.Getenv("ADMIN_JWT_SECRET"),
		AdminTokenTTL:    2 * time.Hour,
	}
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envBool(key string, def bool) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return def
	}
}
