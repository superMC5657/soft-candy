package mail

import (
	"context"
	"fmt"
	"net/smtp"
)

// SMTPSender 走标准 SMTP（QQ 邮箱：smtp.qq.com:587 + STARTTLS + 授权码）。
// net/smtp 会在服务端宣告 STARTTLS 时自动启用加密。
type SMTPSender struct {
	Host string
	Port string
	User string
	Pass string // QQ 邮箱为授权码，不是登录密码
	From string
}

func (s *SMTPSender) Name() string { return "smtp" }

func (s *SMTPSender) Send(_ context.Context, to, subject, body string) error {
	addr := s.Host + ":" + s.Port
	auth := smtp.PlainAuth("", s.User, s.Pass, s.Host)

	msg := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s",
		s.From, to, subject, body)

	if err := smtp.SendMail(addr, auth, s.From, []string{to}, []byte(msg)); err != nil {
		return fmt.Errorf("SMTP 发送失败: %w", err)
	}
	return nil
}
