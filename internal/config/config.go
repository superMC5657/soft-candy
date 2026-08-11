package config

import (
	"os"
	"time"
)

// Config 全部来自环境变量，部署时由 systemd 注入（共识第 5 节单机部署）
type Config struct {
	Port        string
	SiteBaseURL string // 支付回跳与回调拼接用，生产为 https://已备案域名

	StoreDriver string // postgres | memory（memory 仅本地联调）
	DatabaseURL string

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

	// 管理后台（共识第 6 节：单管理员 + 密码 + TOTP + JWT 短令牌）
	AdminPassword   string
	AdminTOTPSecret string // Base32
	AdminJWTSecret  string
	AdminTokenTTL   time.Duration
}

func Load() *Config {
	return &Config{
		Port:        env("PORT", "8080"),
		SiteBaseURL: env("SITE_BASE_URL", "http://localhost:8080"),

		StoreDriver: env("STORE_DRIVER", "memory"),
		DatabaseURL: os.Getenv("DATABASE_URL"),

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

		AdminPassword:   os.Getenv("ADMIN_PASSWORD"),
		AdminTOTPSecret: os.Getenv("ADMIN_TOTP_SECRET"),
		AdminJWTSecret:  os.Getenv("ADMIN_JWT_SECRET"),
		AdminTokenTTL:   2 * time.Hour,
	}
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
