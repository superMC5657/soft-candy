package mail

import "context"

// Sender 是邮件发送抽象（共识第 5 节：MVP 用 QQ SMTP，日后可切阿里云邮件推送）。
// 实现：console（本地联调打印到控制台）、smtp（QQ 邮箱 SMTP）。
type Sender interface {
	Send(ctx context.Context, to, subject, body string) error
	Name() string
}
