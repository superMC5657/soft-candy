// mailtest 是 SMTP 实测工具：按 .env / 环境变量里的 SMTP 配置发一封测试邮件，
// 用于在切 MAIL_PROVIDER=smtp 前验证授权码与送达率。
// 用法：go run ./scripts/mailtest <收件邮箱>
// 依赖 .env 或环境变量：MAIL_PROVIDER=smtp、SMTP_USER、SMTP_PASS（QQ 邮箱为授权码）。
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"soft-candy/internal/config"
	"soft-candy/internal/mail"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "用法: mailtest <收件邮箱>")
		os.Exit(1)
	}
	to := os.Args[1]

	cfg := config.Load()
	if cfg.MailProvider != "smtp" || cfg.SMTPUser == "" || cfg.SMTPPass == "" {
		fmt.Fprintln(os.Stderr, "未配置 SMTP：请在 .env 设置 MAIL_PROVIDER=smtp、SMTP_USER、SMTP_PASS（QQ 邮箱填授权码，非登录密码）")
		os.Exit(1)
	}

	sender := &mail.SMTPSender{
		Host: cfg.SMTPHost,
		Port: cfg.SMTPPort,
		User: cfg.SMTPUser,
		Pass: cfg.SMTPPass,
		From: cfg.SMTPFrom,
	}
	subject := "【软糖铺】SMTP 连通性测试 " + time.Now().Format("2006-01-02 15:04:05")
	body := "这是一封软糖铺 SMTP 实测邮件。\n收到即说明 " + cfg.SMTPHost + " 通道与授权码可用。\n若落在垃圾箱，请在邮箱端加白名单后重测。"

	fmt.Printf("发送中: %s:%s user=%s from=%s → %s\n", cfg.SMTPHost, cfg.SMTPPort, cfg.SMTPUser, cfg.SMTPFrom, to)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := sender.Send(ctx, to, subject, body); err != nil {
		fmt.Fprintln(os.Stderr, "发送失败:", err)
		os.Exit(1)
	}
	fmt.Println("发送成功，请到收件邮箱（含垃圾箱）查收。")
}
