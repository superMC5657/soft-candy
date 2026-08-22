package mail

import (
	"context"
	"crypto/tls"
	"fmt"
	"mime"
	"net"
	"net/smtp"
	"strings"
	"time"
)

// smtpDialTimeout 单次 SMTP 会话（连接+对话）的最坏耗时上限。
// 发邮件在支付回调路径是同步调用，网络故障必须有限时间内返回。
const smtpDialTimeout = 10 * time.Second

// SMTPSender 走标准 SMTP（QQ 邮箱：smtp.qq.com:587 + STARTTLS + 授权码）。
type SMTPSender struct {
	Host string
	Port string
	User string
	Pass string // QQ 邮箱为授权码，不是登录密码
	From string
}

func (s *SMTPSender) Name() string { return "smtp" }

func (s *SMTPSender) Send(ctx context.Context, to, subject, body string) error {
	addr := net.JoinHostPort(s.Host, s.Port)
	dialer := net.Dialer{Timeout: smtpDialTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("SMTP 连接失败: %w", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(smtpDialTimeout))

	client, err := smtp.NewClient(conn, s.Host)
	if err != nil {
		return fmt.Errorf("SMTP 握手失败: %w", err)
	}
	defer client.Close()

	// 服务端宣告 STARTTLS 时立即升级加密（对齐 smtp.SendMail 内部行为）。
	if ok, _ := client.Extension("STARTTLS"); ok {
		if err := client.StartTLS(tlsConfig(s.Host)); err != nil {
			return fmt.Errorf("SMTP STARTTLS 失败: %w", err)
		}
	}
	auth := smtp.PlainAuth("", s.User, s.Pass, s.Host)
	if err := client.Auth(auth); err != nil {
		return fmt.Errorf("SMTP 认证失败（检查授权码）: %w", err)
	}
	if err := client.Mail(s.From); err != nil {
		return fmt.Errorf("SMTP MAIL 失败: %w", err)
	}
	if err := client.Rcpt(to); err != nil {
		return fmt.Errorf("SMTP RCPT 失败: %w", err)
	}
	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("SMTP DATA 失败: %w", err)
	}
	msg := buildMessage(s.From, to, subject, body)
	if _, err := w.Write(msg); err != nil {
		return fmt.Errorf("SMTP 写入报文失败: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("SMTP 提交报文失败: %w", err)
	}
	// 到这里邮件已被服务端接受。QUIT 只是礼貌收尾，失败不代表发送失败——
	// 若返回错误，调用方重试会导致同一封邮件重复发送。
	_ = client.Quit()
	return nil
}

// tlsConfig STARTTLS 升级用：按主机名校验服务器证书。
func tlsConfig(host string) *tls.Config {
	return &tls.Config{ServerName: host}
}

// buildMessage 构造 RFC 5322 报文；Subject 做 RFC 2047 编码，中文主题全客户端可显示。
func buildMessage(from, to, subject, body string) []byte {
	headers := strings.Join([]string{
		"From: " + from,
		"To: " + to,
		"Subject: " + mime.QEncoding.Encode("UTF-8", subject),
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"",
	}, "\r\n")
	return []byte(headers + "\r\n" + body)
}
